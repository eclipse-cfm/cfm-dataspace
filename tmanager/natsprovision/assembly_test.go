//  Copyright (c) 2026 Metaform Systems, Inc
//
//  This program and the accompanying materials are made available under the
//  terms of the Apache License, Version 2.0 which is available at
//  https://www.apache.org/licenses/LICENSE-2.0
//
//  SPDX-License-Identifier: Apache-2.0
//
//  Contributors:
//       Metaform Systems, Inc. - initial API and implementation
//

package natsprovision

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/eclipse-cfm/cfm-dataspace/dataspace"
	"github.com/eclipse-cfm/cfm-dataspace/tmanager/api"
	"github.com/eclipse-cfm/cfm/common/model"
	"github.com/eclipse-cfm/cfm/common/natsclient"
	"github.com/eclipse-cfm/cfm/common/natsfixtures"
	"github.com/eclipse-cfm/cfm/common/system"
	"github.com/nats-io/nats.go"
	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// An assembly that was never initialized, for example because another assembly failed first, can be stopped.
func TestNatsOrchestrationServiceAssembly_StopWithoutInit(t *testing.T) {
	assembly := NewNatsOrchestrationServiceAssembly(natsclient.ClientConfig{}, streamName)

	require.NoError(t, assembly.Finalize())
	require.NoError(t, assembly.Shutdown())
}

// An assembly whose consumer loop was never started can be stopped without waiting for the loop.
func TestNatsOrchestrationServiceAssembly_StopWithoutStart(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
	defer cancel()
	nt, err := natsfixtures.SetupNatsContainer(ctx, cfmBucker)
	require.NoError(t, err)
	defer natsfixtures.TeardownNatsContainer(ctx, nt)

	assembly, initCtx := newTestAssembly(nt.URI)
	require.NoError(t, assembly.Init(initCtx))

	start := time.Now()
	require.NoError(t, assembly.Finalize())
	assert.Less(t, time.Since(start), natsclient.DefaultStopTimeout)
	assert.False(t, assembly.natsClient.Connection.IsClosed(), "other assemblies may still use the connection")

	require.NoError(t, assembly.Shutdown())
	assert.True(t, assembly.natsClient.Connection.IsClosed())
}

// A response that is being handled when the assembly is stopped is completed and acknowledged, and its handler is not
// canceled, before the connection is closed.
func TestNatsOrchestrationServiceAssembly_FinalizeWaitsForResponse(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
	defer cancel()
	nt, err := natsfixtures.SetupNatsContainer(ctx, cfmBucker)
	require.NoError(t, err)
	defer natsfixtures.TeardownNatsContainer(ctx, nt)

	assembly, initCtx := newTestAssembly(nt.URI)
	require.NoError(t, assembly.Init(initCtx))
	handling, release, handlerErr := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	registerDeployHandler(initCtx, func(ctx context.Context, _ model.OrchestrationResponse) error {
		close(handling) // panics if a second response is handled
		<-release
		handlerErr <- ctx.Err()
		return nil
	})
	require.NoError(t, assembly.Start(&initCtx.StartContext))
	publishResponse(t, ctx, nt)
	waitFor(t, ctx, handling, "the response was not dispatched")

	finalized := make(chan error, 1)
	go func() { finalized <- assembly.Finalize() }()
	select {
	case <-finalized:
		t.Fatal("the assembly was finalized before the response was handled")
	case <-time.After(waitDuration):
	}
	close(release)

	require.NoError(t, <-finalized)
	require.NoError(t, <-handlerErr, "the handler must not be canceled")
	assert.False(t, assembly.natsClient.Connection.IsClosed(), "other assemblies may still use the connection")

	require.NoError(t, assembly.Shutdown())
	assert.True(t, assembly.natsClient.Connection.IsClosed())
	require.Eventually(t, func() bool {
		consumer, err := nt.Client.JetStream.Consumer(ctx, streamName, natsclient.ConsumerName(model.DefaultNamespace, natsclient.CFMOrchestrationResponse))
		if err != nil {
			return false
		}
		info, err := consumer.Info(ctx)
		return err == nil && info.AckFloor.Consumer == 1 && info.NumAckPending == 0
	}, 5*time.Second, 50*time.Millisecond, "the response must be acknowledged")
}

// A handler that did not finish in time is canceled only after the connection is closed, so that it cannot acknowledge its
// response.
func TestNatsOrchestrationServiceAssembly_ShutdownClosesConnectionBeforeCancel(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
	defer cancel()
	nt, err := natsfixtures.SetupNatsContainer(ctx, cfmBucker)
	require.NoError(t, err)
	defer natsfixtures.TeardownNatsContainer(ctx, nt)

	assembly, initCtx := newTestAssembly(nt.URI)
	require.NoError(t, assembly.Init(initCtx))
	handling, status := make(chan struct{}), make(chan nats.Status, 1)
	registerDeployHandler(initCtx, func(ctx context.Context, _ model.OrchestrationResponse) error {
		close(handling)
		<-ctx.Done()
		status <- assembly.natsClient.Connection.Status()
		return nil
	})
	require.NoError(t, assembly.Start(&initCtx.StartContext))
	publishResponse(t, ctx, nt)
	waitFor(t, ctx, handling, "the response was not dispatched")

	require.NoError(t, assembly.Shutdown())

	select {
	case connectionStatus := <-status:
		assert.Equal(t, nats.CLOSED, connectionStatus, "the connection must be closed when the handler is canceled")
	case <-ctx.Done():
		t.Fatal("the handler was not canceled")
	}
}

func newTestAssembly(uri string) (*natsOrchestrationServiceAssembly, *system.InitContext) {
	assembly := NewNatsOrchestrationServiceAssembly(natsclient.ClientConfig{URL: uri, Bucket: cfmBucker}, streamName)
	return assembly.(*natsOrchestrationServiceAssembly), &system.InitContext{
		StartContext: system.StartContext{
			Registry:   system.NewServiceRegistry(),
			LogMonitor: system.NoopMonitor{},
			Config:     viper.New(),
			Mode:       system.DevelopmentMode,
		},
	}
}

func registerDeployHandler(ctx *system.InitContext, handler api.ProvisionCallbackHandler) {
	registry := ctx.Registry.Resolve(api.ProvisionHandlerRegistryKey).(api.ProvisionHandlerRegistry)
	registry.Register(dataspace.VPADeployType, handler)
}

func publishResponse(t *testing.T, ctx context.Context, nt *natsfixtures.NatsTestContainer) {
	t.Helper()
	payload, err := json.Marshal(model.OrchestrationResponse{
		ID:                "response-1",
		Success:           true,
		ManifestID:        "manifest-1",
		CorrelationID:     "correlation-1",
		OrchestrationType: dataspace.VPADeployType,
	})
	require.NoError(t, err)
	_, err = nt.Client.JetStream.Publish(ctx, natsclient.CFMOrchestrationResponseSubject, payload)
	require.NoError(t, err)
}

func waitFor(t *testing.T, ctx context.Context, signal <-chan struct{}, message string) {
	t.Helper()
	select {
	case <-signal:
	case <-ctx.Done():
		t.Fatal(message)
	}
}
