package main

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	pb "github.com/centralesupelec/mydocker/docker-api/protobuf"
	"github.com/docker/docker/api/types"
	containerTypes "github.com/docker/docker/api/types/container"
)

// These tests cover the failure paths around the deploy time limit: Docker calls that are
// rejected or that never answer. They reuse the fake of deploy_utils_timeout_test.go and
// override the calls that misbehave.

// dtfFake is a dtFakeDocker whose log, stop and remove calls can fail or stall. A stalled
// call waits for its context or for release, whichever comes first, so a launch stuck in
// it can always be ended by the test.
type dtfFake struct {
	*dtFakeDocker

	logsErr        error // every ContainerLogs call fails with it
	stallFirstLogs bool  // the first ContainerLogs call stalls
	stallStop      bool  // every ContainerStop call stalls
	removeErr      error // every ContainerRemove call fails with it

	mu          sync.Mutex
	logsStalled bool
	release     chan struct{}
	releaseOnce sync.Once
}

func newDtfFake() *dtfFake {
	return &dtfFake{dtFakeDocker: newDtFake(), release: make(chan struct{})}
}

func (f *dtfFake) releaseStalls() {
	f.releaseOnce.Do(func() { close(f.release) })
}

func (f *dtfFake) stall(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-f.release:
		return errors.New("released by the test")
	}
}

func (f *dtfFake) ContainerLogs(ctx context.Context, container string, options types.ContainerLogsOptions) (io.ReadCloser, error) {
	if f.logsErr != nil {
		f.record("logs:" + container)
		return nil, f.logsErr
	}
	f.mu.Lock()
	stall := f.stallFirstLogs && !f.logsStalled
	if stall {
		f.logsStalled = true
	}
	f.mu.Unlock()
	if stall {
		f.record("logs-stalled:" + container)
		return nil, f.stall(ctx)
	}
	return f.dtFakeDocker.ContainerLogs(ctx, container, options)
}

func (f *dtfFake) ContainerStop(ctx context.Context, container string, timeout *time.Duration) error {
	if f.stallStop {
		f.record("stop:" + container)
		return f.stall(ctx)
	}
	return f.dtFakeDocker.ContainerStop(ctx, container, timeout)
}

func (f *dtfFake) ContainerRemove(ctx context.Context, container string, options types.ContainerRemoveOptions) error {
	if f.removeErr != nil {
		f.record("remove:" + container)
		return f.removeErr
	}
	return f.dtFakeDocker.ContainerRemove(ctx, container, options)
}

// dtfLaunch runs launchTerraform and fails the test when the call has not returned the
// given time after its start. It then releases every stalled call and the wait, so the
// package lock is free for the next test.
func dtfLaunch(t *testing.T, f *dtfFake, removeContainerOnError bool, within time.Duration) (*dtStatuses, error) {
	t.Helper()
	statuses := &dtStatuses{}
	done := make(chan error, 1)
	go func() {
		done <- NewDeployUtils(f).launchTerraform(NewTerraformConfig(""), statuses.callback, removeContainerOnError)
	}()
	select {
	case err := <-done:
		return statuses, err
	case <-time.After(within):
		f.releaseStalls()
		select {
		case f.status <- containerTypes.ContainerWaitOKBody{StatusCode: 0}:
		default:
		}
		<-done
		t.Fatalf("launchTerraform had not returned %s after its start with a %q limit, calls %v", within, c.DeployTimeout, f.calls)
		return statuses, nil
	}
}

func dtfAssertTimeoutError(t *testing.T, statuses *dtStatuses, limit string) {
	t.Helper()
	last := statuses.last(t)
	if last.Status != pb.DeployResponse_ERROR || !strings.Contains(last.Error, limit) {
		t.Errorf("last status is %v with error %q, want ERROR naming the %s limit", last.Status, last.Error, limit)
	}
}

func TestDeployTimeoutIsReportedWhenTheLogsCannotBeRead(t *testing.T) {
	dtConfig(t, "100ms")
	f := newDtfFake()
	f.logsErr = errors.New("daemon refused the logs")

	statuses, err := dtfLaunch(t, f, false, 3*time.Second)

	if err != nil {
		t.Fatalf("launchTerraform returned %v after a timeout, want nil", err)
	}
	dtfAssertTimeoutError(t, statuses, "100ms")
}

func TestDeployTimeoutReturnsNilWhenTheRemovalFails(t *testing.T) {
	for name, stopErr := range map[string]error{
		"stop succeeded": nil,
		"stop failed":    errors.New("daemon refused to stop the container"),
	} {
		stopErr := stopErr
		t.Run(name, func(t *testing.T) {
			dtConfig(t, "100ms")
			f := newDtfFake()
			f.stopErr = stopErr
			f.removeErr = errors.New("container is running: stop the container before removing")

			statuses, err := dtfLaunch(t, f, true, 3*time.Second)

			if err != nil {
				t.Fatalf("launchTerraform returned %v after a timeout, want nil: the ERROR went through the callback", err)
			}
			if got := f.count("remove:" + dtNewContainerID); got != 1 {
				t.Errorf("ContainerRemove called %d times, want 1", got)
			}
			dtfAssertTimeoutError(t, statuses, "100ms")
		})
	}
}

func TestDeployTimeoutIsReportedWhenTheStopNeverAnswers(t *testing.T) {
	dtConfig(t, "100ms")
	f := newDtfFake()
	f.stallStop = true

	statuses, err := dtfLaunch(t, f, false, 3*time.Second)

	if err != nil {
		t.Fatalf("launchTerraform returned %v after a timeout, want nil", err)
	}
	if got := f.count("stop:" + dtNewContainerID); got != 1 {
		t.Errorf("ContainerStop called %d times, want 1", got)
	}
	dtfAssertTimeoutError(t, statuses, "100ms")
}

// The periodic log read runs every 5 seconds: a limit just after it lets the first read stall
// across the limit.
func TestDeployTimeoutIsReportedWhenAPeriodicLogReadNeverAnswers(t *testing.T) {
	dtConfig(t, "5500ms")
	f := newDtfFake()
	f.stallFirstLogs = true

	statuses, err := dtfLaunch(t, f, false, 5500*time.Millisecond+3*time.Second)

	if err != nil {
		t.Fatalf("launchTerraform returned %v after a timeout, want nil", err)
	}
	if got := f.count("logs-stalled:" + dtNewContainerID); got != 1 {
		t.Errorf("the periodic log read stalled %d times, want 1 (calls %v)", got, f.calls)
	}
	if got := f.count("stop:" + dtNewContainerID); got != 1 {
		t.Errorf("ContainerStop called %d times, want 1", got)
	}
	dtfAssertTimeoutError(t, statuses, "5.5s")
}
