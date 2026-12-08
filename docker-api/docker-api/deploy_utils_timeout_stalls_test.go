package main

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/docker/docker/api/types"
	containerTypes "github.com/docker/docker/api/types/container"
)

// These tests cover Docker calls that stall around the deploy time limit: the ContainerWait
// request itself, and a final log read whose stall must not leave the removal without time.
// They reuse the fakes of deploy_utils_timeout_test.go and deploy_utils_timeout_failures_test.go.

// dtsFake is a dtfFake whose ContainerWait call can stall before handing out its channels, and
// whose ContainerRemove refuses a context that is already over, as the Docker HTTP client does.
type dtsFake struct {
	*dtfFake

	stallWait bool // ContainerWait stalls until its context ends or the test releases it

	smu            sync.Mutex
	expiredRemoves int
}

func newDtsFake() *dtsFake {
	return &dtsFake{dtfFake: newDtfFake()}
}

func (f *dtsFake) ContainerWait(ctx context.Context, container string, condition containerTypes.WaitCondition) (<-chan containerTypes.ContainerWaitOKBody, <-chan error) {
	if f.stallWait {
		f.record("wait-stalled:" + container)
		_ = f.stall(ctx)
		return f.status, f.waitErr
	}
	return f.dtfFake.ContainerWait(ctx, container, condition)
}

func (f *dtsFake) ContainerRemove(ctx context.Context, container string, options types.ContainerRemoveOptions) error {
	if err := ctx.Err(); err != nil {
		f.smu.Lock()
		f.expiredRemoves++
		f.smu.Unlock()
		f.record("remove-expired:" + container)
		return err
	}
	return f.dtfFake.ContainerRemove(ctx, container, options)
}

// dtsLaunch runs launchTerraform on a dtsFake and fails the test when the call has not
// returned within the given time. It then releases every stalled call and the wait, so the
// package lock is free for the next test.
func dtsLaunch(t *testing.T, f *dtsFake, removeContainerOnError bool, within time.Duration) (*dtStatuses, error) {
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

func TestDeployTimeoutIsReportedWhenContainerWaitNeverAnswers(t *testing.T) {
	dtConfig(t, "100ms")
	f := newDtsFake()
	f.stallWait = true

	statuses, err := dtsLaunch(t, f, false, 3*time.Second)

	if err != nil {
		t.Fatalf("launchTerraform returned %v after a timeout, want nil", err)
	}
	if got := f.count("stop:" + dtNewContainerID); got != 1 {
		t.Errorf("ContainerStop called %d times, want 1 (calls %v)", got, f.calls)
	}
	dtfAssertTimeoutError(t, statuses, "100ms")
}

func TestDeployTimeoutRemovalHasItsOwnTimeAfterAStalledLogRead(t *testing.T) {
	dtConfig(t, "100ms")
	f := newDtsFake()
	f.stallFirstLogs = true

	statuses, err := dtsLaunch(t, f, true, 3*time.Second)

	if err != nil {
		t.Fatalf("launchTerraform returned %v after a timeout, want nil", err)
	}
	if got := f.count("logs-stalled:" + dtNewContainerID); got != 1 {
		t.Errorf("the final log read stalled %d times, want 1 (calls %v)", got, f.calls)
	}
	f.smu.Lock()
	expired := f.expiredRemoves
	f.smu.Unlock()
	if expired != 0 {
		t.Errorf("ContainerRemove got an expired context %d times: the stalled log read used up its time", expired)
	}
	if got := f.count("remove:" + dtNewContainerID); got != 1 {
		t.Errorf("ContainerRemove reached Docker %d times, want 1 (calls %v)", got, f.calls)
	}
	dtfAssertTimeoutError(t, statuses, "100ms")
}
