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
	networkTypes "github.com/docker/docker/api/types/network"
	specs "github.com/opencontainers/image-spec/specs-go/v1"
)

// These tests drive DeployUtils.launchTerraform against a fake Docker client. The deploy
// container is whatever the fake says it is: running for ever, or ended with an exit code.
//
// The package-level lock in launchTerraform is held until the call returns, so every test
// lets its launch end, even when it fails.

const dtNewContainerID = "dt-new"

// dtFakeDocker answers only what launchTerraform asks. The embedded interface is nil on
// purpose: a call the tests do not expect panics.
type dtFakeDocker struct {
	deployUtilsDockerClient

	mu    sync.Mutex
	calls []string // "name" or "name:containerID", in call order

	existing   []types.Container
	inspect    map[string]types.ContainerJSON
	inspectErr map[string]error
	stopErr    error

	// status is what ContainerWait hands out. A test that wants the container to end puts a
	// value in it; otherwise the container runs for ever.
	status  chan containerTypes.ContainerWaitOKBody
	waitErr chan error
}

func newDtFake() *dtFakeDocker {
	return &dtFakeDocker{
		inspect:    map[string]types.ContainerJSON{},
		inspectErr: map[string]error{},
		status:     make(chan containerTypes.ContainerWaitOKBody, 1),
		waitErr:    make(chan error),
	}
}

func (f *dtFakeDocker) record(call string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call)
}

// count returns how many times a call was made ("stop:dt-new"), "" counting nothing.
func (f *dtFakeDocker) count(call string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, got := range f.calls {
		if got == call {
			n++
		}
	}
	return n
}

// index returns the position of the last call with that name, or -1.
func (f *dtFakeDocker) index(call string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	last := -1
	for i, got := range f.calls {
		if got == call {
			last = i
		}
	}
	return last
}

// firstIndex returns the position of the first call with that name, or -1.
func (f *dtFakeDocker) firstIndex(call string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, got := range f.calls {
		if got == call {
			return i
		}
	}
	return -1
}

// endContainer makes the deploy container end with that exit code, as if Terraform finished.
func (f *dtFakeDocker) endContainer(exitCode int, stateError string) {
	f.inspect[dtNewContainerID] = dtInspectJSON(exitCode, stateError, time.Now())
	f.status <- containerTypes.ContainerWaitOKBody{StatusCode: int64(exitCode)}
}

func dtInspectJSON(exitCode int, stateError string, startedAt time.Time) types.ContainerJSON {
	return types.ContainerJSON{ContainerJSONBase: &types.ContainerJSONBase{
		State: &types.ContainerState{
			ExitCode:  exitCode,
			Error:     stateError,
			StartedAt: startedAt.UTC().Format(time.RFC3339Nano),
		},
	}}
}

func (f *dtFakeDocker) ImagePull(ctx context.Context, ref string, options types.ImagePullOptions) (io.ReadCloser, error) {
	f.record("pull")
	return io.NopCloser(strings.NewReader("")), nil
}

func (f *dtFakeDocker) ContainerList(ctx context.Context, options types.ContainerListOptions) ([]types.Container, error) {
	f.record("list")
	return f.existing, nil
}

func (f *dtFakeDocker) ContainerCreate(ctx context.Context, config *containerTypes.Config, hostConfig *containerTypes.HostConfig, networkingConfig *networkTypes.NetworkingConfig, platform *specs.Platform, containerName string) (containerTypes.ContainerCreateCreatedBody, error) {
	f.record("create")
	return containerTypes.ContainerCreateCreatedBody{ID: dtNewContainerID}, nil
}

func (f *dtFakeDocker) ContainerStart(ctx context.Context, container string, options types.ContainerStartOptions) error {
	f.record("start:" + container)
	return nil
}

func (f *dtFakeDocker) ContainerWait(ctx context.Context, container string, condition containerTypes.WaitCondition) (<-chan containerTypes.ContainerWaitOKBody, <-chan error) {
	f.record("wait:" + container)
	return f.status, f.waitErr
}

func (f *dtFakeDocker) ContainerInspect(ctx context.Context, container string) (types.ContainerJSON, error) {
	f.record("inspect:" + container)
	f.mu.Lock()
	defer f.mu.Unlock()
	if err, ok := f.inspectErr[container]; ok {
		return types.ContainerJSON{}, err
	}
	if inspected, ok := f.inspect[container]; ok {
		return inspected, nil
	}
	return dtInspectJSON(0, "", time.Now()), nil
}

func (f *dtFakeDocker) ContainerLogs(ctx context.Context, container string, options types.ContainerLogsOptions) (io.ReadCloser, error) {
	f.record("logs:" + container)
	return dockerStream("TASK [ceph_install : Install Ceph dependencies]\n"), nil
}

func (f *dtFakeDocker) ContainerRemove(ctx context.Context, container string, options types.ContainerRemoveOptions) error {
	f.record("remove:" + container)
	return nil
}

// ContainerStop is a method of deployUtilsDockerClient (the stub adds it), so this fake is
// checked against the interface at compile time. A successful stop ends the container the way
// Docker does (exit 137 after SIGKILL), so code that waits on ContainerWait after the stop
// is released too; a failed stop leaves it running.
func (f *dtFakeDocker) ContainerStop(ctx context.Context, container string, timeout *time.Duration) error {
	f.record("stop:" + container)
	if f.stopErr != nil {
		return f.stopErr
	}
	f.mu.Lock()
	if _, set := f.inspect[container]; !set {
		f.inspect[container] = dtInspectJSON(137, "", time.Now())
	}
	f.mu.Unlock()
	select {
	case f.status <- containerTypes.ContainerWaitOKBody{StatusCode: 137}:
	default:
	}
	return nil
}

// dtStatuses records what launchTerraform sends to the back, a copy per call because the
// code reuses one DeployStatus.
type dtStatuses struct {
	mu  sync.Mutex
	got []DeployStatus
}

func (r *dtStatuses) callback(status *DeployStatus) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.got = append(r.got, *status)
	return nil
}

func (r *dtStatuses) last(t *testing.T) DeployStatus {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.got) == 0 {
		t.Fatalf("launchTerraform sent no status at all")
	}
	return r.got[len(r.got)-1]
}

// dtConfig sets the deploy settings for one test and puts the old ones back after it.
func dtConfig(t *testing.T, timeout string) {
	t.Helper()
	saved := c
	c.DeployImage = "registry.example.org/mydocker/deploy:test"
	c.Environment = "test"
	c.DeployTimeout = timeout
	t.Cleanup(func() { c = saved })
}

// dtLaunch runs launchTerraform and fails the test, instead of hanging it, when the call is
// still waiting after three seconds. The wait is then released so the package lock is free
// for the next test.
func dtLaunch(t *testing.T, f *dtFakeDocker, removeContainerOnError bool) (*dtStatuses, error) {
	t.Helper()
	statuses := &dtStatuses{}
	done := make(chan error, 1)
	go func() {
		done <- NewDeployUtils(f).launchTerraform(NewTerraformConfig(""), statuses.callback, removeContainerOnError)
	}()
	select {
	case err := <-done:
		return statuses, err
	case <-time.After(3 * time.Second):
		select {
		case f.status <- containerTypes.ContainerWaitOKBody{StatusCode: 0}:
		default:
		}
		<-done
		t.Fatalf("launchTerraform was still waiting for the deploy container 3 s after a %q limit: nothing stops the wait", c.DeployTimeout)
		return statuses, nil
	}
}

func TestDeployTimeoutStopsTheContainerAndReportsTheLimit(t *testing.T) {
	for _, removeContainerOnError := range []bool{true, false} {
		name := "container kept"
		wantRemoved := 0
		if removeContainerOnError {
			name = "container removed"
			wantRemoved = 1
		}
		t.Run(name, func(t *testing.T) {
			dtConfig(t, "100ms")
			f := newDtFake()

			statuses, err := dtLaunch(t, f, removeContainerOnError)

			if err != nil {
				t.Fatalf("launchTerraform returned %v after a timeout, want nil: the ERROR goes through the callback", err)
			}
			if got := f.count("stop:" + dtNewContainerID); got != 1 {
				t.Errorf("ContainerStop called %d times on the deploy container, want 1", got)
			}
			last := statuses.last(t)
			if last.Status != pb.DeployResponse_ERROR {
				t.Errorf("last status is %v, want ERROR", last.Status)
			}
			if !strings.Contains(last.Error, "100ms") {
				t.Errorf("error %q does not name the 100ms limit", last.Error)
			}
			if !strings.Contains(last.Error, "Terraform state") {
				t.Errorf("error %q does not tell the operator to check the cluster VMs against the Terraform state", last.Error)
			}
			if got := f.count("remove:" + dtNewContainerID); got != wantRemoved {
				t.Errorf("ContainerRemove called %d times, want %d (removeContainerOnError=%v)", got, wantRemoved, removeContainerOnError)
			}
		})
	}
}

func TestDeployTimeoutReadsTheLogsAfterTheStop(t *testing.T) {
	dtConfig(t, "100ms")
	f := newDtFake()

	statuses, err := dtLaunch(t, f, true)

	if err != nil {
		t.Fatalf("launchTerraform returned %v, want nil", err)
	}
	stopAt := f.firstIndex("stop:" + dtNewContainerID)
	lastLogsAt := f.index("logs:" + dtNewContainerID)
	if stopAt < 0 || lastLogsAt < stopAt {
		t.Errorf("want the last log read after the stop, got stop at %d and last logs at %d in %v", stopAt, lastLogsAt, f.calls)
	}
	last := statuses.last(t)
	if !strings.Contains(last.Logs, "Install Ceph dependencies") {
		t.Errorf("final status carries logs %q, want the output of the container", last.Logs)
	}
	if last.Status != pb.DeployResponse_ERROR {
		t.Errorf("final status is %v, want ERROR", last.Status)
	}
}

func TestDeployTimeoutErrorIsNotRewrittenByTheExitCode(t *testing.T) {
	cases := map[string]struct {
		exitCode   int
		stateError string
	}{
		"killed, empty state error": {137, ""},
		"terminated by a signal":    {143, "signal: terminated"},
		"exit 0 after the stop":     {0, ""},
	}
	for name, tc := range cases {
		tc := tc
		t.Run(name, func(t *testing.T) {
			dtConfig(t, "100ms")
			f := newDtFake()
			f.inspect[dtNewContainerID] = dtInspectJSON(tc.exitCode, tc.stateError, time.Now())

			statuses, err := dtLaunch(t, f, false)

			if err != nil {
				t.Fatalf("launchTerraform returned %v, want nil", err)
			}
			last := statuses.last(t)
			if last.Status != pb.DeployResponse_ERROR {
				t.Errorf("final status is %v, want ERROR whatever the exit code", last.Status)
			}
			if !strings.Contains(last.Error, "100ms") {
				t.Errorf("final error %q lost the limit after the exit code check", last.Error)
			}
		})
	}
}

// Guard: a deploy that ends under the limit is untouched. Passes before the change.
func TestDeployEndingBeforeTheLimitIsDoneAndNotStopped(t *testing.T) {
	dtConfig(t, "30s")
	f := newDtFake()
	f.endContainer(0, "")

	statuses, err := dtLaunch(t, f, false)

	if err != nil {
		t.Fatalf("launchTerraform returned %v, want nil", err)
	}
	last := statuses.last(t)
	if last.Status != pb.DeployResponse_DONE || last.Error != "" {
		t.Errorf("final status is %v with error %q, want DONE and no error", last.Status, last.Error)
	}
	if got := f.count("stop:" + dtNewContainerID); got != 0 {
		t.Errorf("ContainerStop called %d times on a container that ended on its own, want 0", got)
	}
	if got := f.count("remove:" + dtNewContainerID); got != 1 {
		t.Errorf("ContainerRemove called %d times after a good deploy, want 1", got)
	}
}

func TestDeployTimeoutStillReportsWhenTheStopFails(t *testing.T) {
	dtConfig(t, "100ms")
	f := newDtFake()
	f.stopErr = errors.New("daemon refused to stop the container")

	statuses, _ := dtLaunch(t, f, false)

	if got := f.count("stop:" + dtNewContainerID); got != 1 {
		t.Errorf("ContainerStop called %d times, want 1", got)
	}
	last := statuses.last(t)
	if last.Status != pb.DeployResponse_ERROR || !strings.Contains(last.Error, "100ms") {
		t.Errorf("final status is %v with error %q, want ERROR naming the 100ms limit even when the stop failed", last.Status, last.Error)
	}
}

func TestDeployContainerOlderThanTheLimitIsStoppedRemovedAndReplaced(t *testing.T) {
	dtConfig(t, "1h")
	f := newDtFake()
	f.existing = []types.Container{{ID: "dt-old", State: "running"}}
	f.inspect["dt-old"] = dtInspectJSON(0, "", time.Now().Add(-2*time.Hour))
	f.endContainer(0, "")

	statuses, err := dtLaunch(t, f, false)

	if err != nil {
		t.Fatalf("launchTerraform returned %v, want nil: the old container is cleaned and the deploy goes on", err)
	}
	stopAt, removeAt, createAt := f.firstIndex("stop:dt-old"), f.firstIndex("remove:dt-old"), f.firstIndex("create")
	if stopAt < 0 || removeAt < stopAt || createAt < removeAt {
		t.Errorf("want stop, then remove of dt-old, then create; got stop %d, remove %d, create %d in %v", stopAt, removeAt, createAt, f.calls)
	}
	if last := statuses.last(t); last.Status != pb.DeployResponse_DONE {
		t.Errorf("final status is %v, want DONE for the replacement deploy", last.Status)
	}
}

// Guard: a young running container still blocks a second launch. Passes before the change.
func TestDeployContainerYoungerThanTheLimitStillSkips(t *testing.T) {
	dtConfig(t, "1h")
	f := newDtFake()
	f.existing = []types.Container{{ID: "dt-old", State: "running"}}
	f.inspect["dt-old"] = dtInspectJSON(0, "", time.Now().Add(-10*time.Minute))

	_, err := dtLaunch(t, f, false)

	var skipped *SkippedError
	if !errors.As(err, &skipped) || !strings.Contains(skipped.Message, "already running") {
		t.Fatalf("launchTerraform returned %v, want a SkippedError saying a deploy container is already running", err)
	}
	for _, call := range []string{"stop:dt-old", "remove:dt-old", "create"} {
		if got := f.count(call); got != 0 {
			t.Errorf("%s called %d times on a container younger than the limit, want 0", call, got)
		}
	}
}

// Guard: a running container whose age cannot be read is left alone. Passes before the change.
func TestDeployContainerWithNoUsableStartTimeIsLeftAlone(t *testing.T) {
	t.Run("start time that does not parse", func(t *testing.T) {
		dtConfig(t, "1h")
		f := newDtFake()
		f.existing = []types.Container{{ID: "dt-old", State: "running"}}
		f.inspect["dt-old"] = types.ContainerJSON{ContainerJSONBase: &types.ContainerJSONBase{
			State: &types.ContainerState{StartedAt: "not a date"},
		}}

		_, err := dtLaunch(t, f, false)

		var skipped *SkippedError
		if !errors.As(err, &skipped) {
			t.Fatalf("launchTerraform returned %v, want a SkippedError", err)
		}
		for _, call := range []string{"stop:dt-old", "remove:dt-old", "create"} {
			if got := f.count(call); got != 0 {
				t.Errorf("%s called %d times, want 0 when the age is unknown", call, got)
			}
		}
	})
	t.Run("inspect fails", func(t *testing.T) {
		dtConfig(t, "1h")
		f := newDtFake()
		f.existing = []types.Container{{ID: "dt-old", State: "running"}}
		f.inspectErr["dt-old"] = errors.New("inspect broke")

		_, err := dtLaunch(t, f, false)

		var skipped *SkippedError
		if !errors.As(err, &skipped) {
			t.Fatalf("launchTerraform returned %v, want a SkippedError: a container of unknown age is not touched", err)
		}
		for _, call := range []string{"stop:dt-old", "remove:dt-old", "create"} {
			if got := f.count(call); got != 0 {
				t.Errorf("%s called %d times, want 0 when inspect failed", call, got)
			}
		}
	})
}

func TestDeployTimeoutIsReadFromTheConfiguration(t *testing.T) {
	cases := map[string]struct {
		configured string
		want       time.Duration
	}{
		"absent gives 60 minutes":    {"", 60 * time.Minute},
		"a duration is used":         {"90m", 90 * time.Minute},
		"seconds work too":           {"45s", 45 * time.Second},
		"garbage gives the default":  {"soon", 60 * time.Minute},
		"zero gives the default":     {"0s", 60 * time.Minute},
		"negative gives the default": {"-5m", 60 * time.Minute},
	}
	for name, tc := range cases {
		tc := tc
		t.Run(name, func(t *testing.T) {
			dtConfig(t, tc.configured)
			if got := deployTimeout(); got != tc.want {
				t.Errorf("deployTimeout() with DeployTimeout %q is %v, want %v", tc.configured, got, tc.want)
			}
		})
	}
}
