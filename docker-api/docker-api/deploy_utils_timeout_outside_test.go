package main

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	pb "github.com/centralesupelec/mydocker/docker-api/protobuf"
	"github.com/docker/docker/api/types"
	containerTypes "github.com/docker/docker/api/types/container"
)

// These tests cover a progress send that blocks across the limit, a stale-container recovery
// whose Docker calls never answer, and a very short limit that must still let the stop reach
// Docker. They reuse the fakes of deploy_utils_timeout_test.go and
// deploy_utils_timeout_failures_test.go.

// dtoBlockingStatuses records the statuses like dtStatuses, and blocks the first periodic log
// send (a RUNNING status that carries logs) until release is closed, as a gRPC Send does when
// the back stops reading the stream.
type dtoBlockingStatuses struct {
	mu      sync.Mutex
	got     []DeployStatus
	blocked bool
	release chan struct{}
}

func (r *dtoBlockingStatuses) callback(status *DeployStatus) error {
	r.mu.Lock()
	r.got = append(r.got, *status)
	block := !r.blocked && status.Status == pb.DeployResponse_RUNNING && status.Logs != ""
	if block {
		r.blocked = true
	}
	r.mu.Unlock()
	if block {
		<-r.release
	}
	return nil
}

func (r *dtoBlockingStatuses) last(t *testing.T) DeployStatus {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.got) == 0 {
		t.Fatalf("launchTerraform sent no status at all")
	}
	return r.got[len(r.got)-1]
}

// The periodic send comes after 5 seconds: a 6 second limit falls while it is blocked.
func TestDeployTimeoutStopsTheContainerWhileAProgressSendIsBlocked(t *testing.T) {
	dtConfig(t, "6s")
	f := newDtFake()
	statuses := &dtoBlockingStatuses{release: make(chan struct{})}
	done := make(chan error, 1)
	go func() {
		done <- NewDeployUtils(f).launchTerraform(NewTerraformConfig(""), statuses.callback, false)
	}()

	stopped := false
	deadline := time.Now().Add(9 * time.Second)
	for time.Now().Before(deadline) {
		if f.count("stop:"+dtNewContainerID) > 0 {
			stopped = true
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !stopped {
		t.Errorf("ContainerStop not called 9 s after the start with a 6s limit while a progress send was blocked (calls %v)", f.calls)
	}
	close(statuses.release)

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("launchTerraform returned %v after a timeout, want nil", err)
		}
	case <-time.After(10 * time.Second):
		select {
		case f.status <- containerTypes.ContainerWaitOKBody{StatusCode: 0}:
		default:
		}
		<-done
		t.Fatalf("launchTerraform had not returned 10 s after the progress send was released")
	}
	last := statuses.last(t)
	if last.Status != pb.DeployResponse_ERROR || !strings.Contains(last.Error, "6s") {
		t.Errorf("last status is %v with error %q, want ERROR naming the 6s limit", last.Status, last.Error)
	}
}

// A recovery stop that never answers ends with its own deadline and frees the lock.
func TestDeployStaleRecoveryStopThatNeverAnswersReleasesTheLock(t *testing.T) {
	dtConfig(t, "3s")
	f := newDtfFake()
	f.stallStop = true
	f.existing = []types.Container{{ID: "dt-old", State: "running"}}
	f.inspect["dt-old"] = dtInspectJSON(0, "", time.Now().Add(-2*time.Hour))

	_, err := dtfLaunch(t, f, false, 6*time.Second)

	if err == nil {
		t.Errorf("launchTerraform returned nil after a stale stop that never answered, want an error")
	}
	if got := f.count("create"); got != 0 {
		t.Errorf("ContainerCreate called %d times after a failed stale stop, want 0", got)
	}
	select {
	case lock <- struct{}{}:
		<-lock
	default:
		t.Errorf("the deploy lock is still held after launchTerraform returned")
	}
}

// dtoDeadlineFake records how much time each ContainerStop context had left when called.
type dtoDeadlineFake struct {
	*dtFakeDocker

	dmu      sync.Mutex
	stopLeft []time.Duration
}

func (f *dtoDeadlineFake) ContainerStop(ctx context.Context, container string, timeout *time.Duration) error {
	left := time.Duration(-1)
	if deadline, ok := ctx.Deadline(); ok {
		left = time.Until(deadline)
	}
	f.dmu.Lock()
	f.stopLeft = append(f.stopLeft, left)
	f.dmu.Unlock()
	return f.dtFakeDocker.ContainerStop(ctx, container, timeout)
}

func TestDeployTimeoutOfOneNanosecondStillGivesTheStopTime(t *testing.T) {
	dtConfig(t, "1ns")
	f := &dtoDeadlineFake{dtFakeDocker: newDtFake()}
	statuses := &dtStatuses{}
	done := make(chan error, 1)
	go func() {
		done <- NewDeployUtils(f).launchTerraform(NewTerraformConfig(""), statuses.callback, false)
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("launchTerraform returned %v after a timeout, want nil", err)
		}
	case <-time.After(5 * time.Second):
		select {
		case f.status <- containerTypes.ContainerWaitOKBody{StatusCode: 0}:
		default:
		}
		<-done
		t.Fatalf("launchTerraform had not returned 5 s after a 1ns limit")
	}

	f.dmu.Lock()
	lefts := append([]time.Duration(nil), f.stopLeft...)
	f.dmu.Unlock()
	if len(lefts) != 1 {
		t.Fatalf("ContainerStop called %d times, want 1", len(lefts))
	}
	if lefts[0] < time.Second {
		t.Errorf("ContainerStop got a context with %v left, want at least 1s so the request reaches Docker", lefts[0])
	}
	last := statuses.last(t)
	if last.Status != pb.DeployResponse_ERROR || !strings.Contains(last.Error, "1ns") {
		t.Errorf("last status is %v with error %q, want ERROR naming the 1ns limit", last.Status, last.Error)
	}
}
