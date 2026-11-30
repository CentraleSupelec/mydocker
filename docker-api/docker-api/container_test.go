package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/mount"
	"github.com/docker/docker/api/types/network"
	"github.com/docker/docker/api/types/swarm"
	"github.com/docker/docker/errdefs"
	log "github.com/sirupsen/logrus"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/Workiva/go-datastructures/queue"
	pb "github.com/centralesupelec/mydocker/docker-api/protobuf"
	"github.com/docker/docker/client"
	"github.com/stretchr/testify/assert"
)

func TestGetOrCreateContainer(t *testing.T) {
	cli, err := client.NewClientWithOpts(client.WithVersion("1.39"))
	if err != nil {
		t.Skipf("Skipping test because Docker client is not available : %v", err)
		return
	}
	info, err := cli.Info(context.TODO())
	if err != nil {
		t.Skipf("Skipping test because Docker info is not available : %v", err)
		return
	}
	if info.Swarm.ControlAvailable != true {
		t.Skip("Skipping test because node is not a swarm manager")
		return
	}
	c = config{
		PortThreshold: 75,
		PortSize:      150,
		PortMin:       10000,
		PortMax:       15000,
	}
	log.SetLevel(log.DebugLevel)
	in, out := make(chan *pb.ContainerRequest, c.Worker), make(chan *pb.ContainerResponse, c.Worker)
	createRbdImageIn, createRbdImageOut := make(chan CreateRbdImageWorkerRequest, c.Worker), make(chan CreateRbdImageWorkerResponse, c.Worker)

	if err != nil {
		t.Error(err)
	}

	ports := queue.New(c.PortSize)
	ctx := context.Background()
	go portsWorker(ctx, ports, cli)

	go getOrCreateContainer(in, out, cli, ports, createRbdImageIn, createRbdImageOut, 0)

	r := &pb.ContainerRequest{
		UserID:   "test",
		CourseID: "test",
		ImageID:  "rastasheep/ubuntu-sshd:latest",
		Metadata: &pb.Metadata{},
		Options:  &pb.ContainerRequestOptions{},
		Ports: []*pb.RequestPort{
			{
				PortToMap: 8888,
			},
		},
	}

	in <- r

	select {
	case data := <-out:
		assert.Equal(t, data.GetPorts()[0].GetMapTo(), uint32(10000))
		t.Log(data.IpAddress)
	}

	responsePorts := map[uint32]*pb.ResponsePort{
		uint32(8888): {MapTo: 10000, PortToMap: 8888},
	}
	here, id, _, _, _, _, _, err := exist("test-test", responsePorts, cli)
	assert.Nil(t, err)
	assert.True(t, here)

	err = deleteService(id, cli)
	assert.Nil(t, err)

	here, id, _, _, _, _, _, err = exist("test-test", responsePorts, cli)
	assert.False(t, here)
	assert.Nil(t, err)
}

type testingCreateStudentVolumeDockerClient struct {
	mock.Mock
	createStudentVolumeDockerClient
}

func (t *testingCreateStudentVolumeDockerClient) ServiceList(ctx context.Context, options types.ServiceListOptions) ([]swarm.Service, error) {
	args := t.Called(ctx, options)
	return args.Get(0).([]swarm.Service), args.Error(1)
}

type testingDockerExistenceCheckClientlient struct {
	mock.Mock
	dockerExistenceCheckClient
}

func (t *testingDockerExistenceCheckClientlient) TaskList(ctx context.Context, options types.TaskListOptions) ([]swarm.Task, error) {
	args := t.Called(ctx, options)
	return args.Get(0).([]swarm.Task), args.Error(1)
}

type ContainerTestSuite struct {
	suite.Suite
	mocks []*mock.Call
}

func (suite *ContainerTestSuite) SetupTest() {
	suite.mocks = []*mock.Call{}
}

func (suite *ContainerTestSuite) AfterTest() {
	for _, m := range suite.mocks {
		m.Unset()
	}
}

func (suite *ContainerTestSuite) TestCanCreateStudentVolumeNoService() {
	stubClient := new(testingCreateStudentVolumeDockerClient)
	suite.mocks = append(suite.mocks,
		stubClient.On(
			"ServiceList", mock.Anything, mock.Anything,
		).Return(make([]swarm.Service, 0), nil).Times(1),
	)
	result, err := canCreateStudentVolume(stubClient, &pb.ContainerRequest{
		UserID: "1",
		Options: &pb.ContainerRequestOptions{
			StorageBackend: pb.StorageBackend_RBD,
		},
	})
	suite.Nil(err)
	suite.Equal(true, result)
	stubClient.AssertExpectations(suite.T())
}

func (suite *ContainerTestSuite) TestShouldBeReplaced() {
	stubClient := new(testingDockerExistenceCheckClientlient)
	matcher := func(serviceName string) func(options types.TaskListOptions) bool {
		return func(options types.TaskListOptions) bool {
			return findStringInListCaseInsensitive(serviceName, options.Filters.Get("service"))
		}
	}
	suite.mocks = append(suite.mocks, stubClient.
		On(
			"TaskList", mock.Anything, mock.MatchedBy(matcher("startingService")),
		).
		Return([]swarm.Task{
			{
				Status: swarm.TaskStatus{State: swarm.TaskStateStarting},
			},
		}, nil))
	suite.mocks = append(suite.mocks, stubClient.
		On(
			"TaskList", mock.Anything, mock.MatchedBy(matcher("errorService")),
		).
		Return([]swarm.Task{
			{
				Status: swarm.TaskStatus{State: swarm.TaskStateStarting},
			},
			{
				Status: swarm.TaskStatus{State: swarm.TaskStateFailed},
			},
		}, nil),
	)
	suite.mocks = append(suite.mocks, stubClient.
		On(
			"TaskList", mock.Anything, mock.MatchedBy(matcher("completedService")),
		).
		Return([]swarm.Task{
			{
				Status: swarm.TaskStatus{State: swarm.TaskStateComplete},
			},
		}, nil),
	)

	runningService := swarm.Service{Spec: swarm.ServiceSpec{Annotations: swarm.Annotations{Name: "runningService"}}, ServiceStatus: &swarm.ServiceStatus{
		RunningTasks: 1,
		DesiredTasks: 1,
	}}
	result, err := shouldServiceBeReplaced(runningService, stubClient)
	suite.False(result)
	suite.Nil(err)
	startingService := swarm.Service{Spec: swarm.ServiceSpec{Annotations: swarm.Annotations{Name: "startingService"}}, ServiceStatus: &swarm.ServiceStatus{
		RunningTasks: 0,
		DesiredTasks: 1,
	}}
	result, err = shouldServiceBeReplaced(startingService, stubClient)
	suite.False(result)
	suite.Nil(err)
	errorService := swarm.Service{Spec: swarm.ServiceSpec{Annotations: swarm.Annotations{Name: "errorService"}}, ServiceStatus: &swarm.ServiceStatus{
		RunningTasks: 0,
		DesiredTasks: 1,
	}}
	result, err = shouldServiceBeReplaced(errorService, stubClient)
	suite.True(result)
	suite.Nil(err)
	completedService := swarm.Service{Spec: swarm.ServiceSpec{Annotations: swarm.Annotations{Name: "completedService"}}, ServiceStatus: &swarm.ServiceStatus{
		RunningTasks: 0,
		DesiredTasks: 1,
	}}
	result, err = shouldServiceBeReplaced(completedService, stubClient)
	suite.True(result)
	suite.Nil(err)
	stubClient.AssertExpectations(suite.T())
}

func (suite *ContainerTestSuite) TestCanCreateStudentVolumeServiceNoMount() {
	stubClient := new(testingCreateStudentVolumeDockerClient)
	suite.mocks = append(suite.mocks,
		stubClient.On(
			"ServiceList", mock.Anything, mock.Anything,
		).Return([]swarm.Service{
			{
				ID: "serviceID",
				Spec: swarm.ServiceSpec{
					TaskTemplate: swarm.TaskSpec{
						ContainerSpec: &swarm.ContainerSpec{
							Mounts: []mount.Mount{
								{
									Source: "another-source",
								},
							},
						},
					},
				},
			},
		}, nil).Times(1),
	)
	result, err := canCreateStudentVolume(stubClient, &pb.ContainerRequest{
		UserID: "1",
		Options: &pb.ContainerRequestOptions{
			StorageBackend: pb.StorageBackend_RBD,
		},
	})
	suite.Nil(err)
	suite.Equal(true, result)
	stubClient.AssertExpectations(suite.T())
}

func (suite *ContainerTestSuite) TestCanCreateStudentVolumeServiceMount() {
	stubClient := new(testingCreateStudentVolumeDockerClient)
	suite.mocks = append(suite.mocks,
		stubClient.On(
			"ServiceList", mock.Anything, mock.Anything,
		).Return([]swarm.Service{
			{
				ID: "serviceID",
				Spec: swarm.ServiceSpec{
					TaskTemplate: swarm.TaskSpec{
						ContainerSpec: &swarm.ContainerSpec{
							Mounts: []mount.Mount{
								{
									Source: "student-1",
								},
							},
						},
					},
				},
			},
		}, nil).Times(1),
	)
	result, err := canCreateStudentVolume(stubClient, &pb.ContainerRequest{
		UserID: "1",
		Options: &pb.ContainerRequestOptions{
			StorageBackend: pb.StorageBackend_RBD,
		},
	})
	suite.NotNil(err)
	suite.Equal(false, result)
	stubClient.AssertExpectations(suite.T())
}

func (suite *ContainerTestSuite) TestCanCreateStudentVolumeNFS() {
	stubClient := new(testingCreateStudentVolumeDockerClient)
	stubClient.AssertNotCalled(suite.T(), "ServiceList", mock.Anything, mock.Anything)
	result, err := canCreateStudentVolume(stubClient, &pb.ContainerRequest{
		UserID: "1",
		Options: &pb.ContainerRequestOptions{
			StorageBackend: pb.StorageBackend_NFS,
		},
	})
	suite.Nil(err)
	suite.Equal(true, result)
	stubClient.AssertExpectations(suite.T())
}

func (suite *ContainerTestSuite) TestCanCreateStudentVolumeLocal() {
	stubClient := new(testingCreateStudentVolumeDockerClient)
	stubClient.AssertNotCalled(suite.T(), "ServiceList", mock.Anything, mock.Anything)
	result, err := canCreateStudentVolume(stubClient, &pb.ContainerRequest{
		UserID: "1",
		Options: &pb.ContainerRequestOptions{
			StorageBackend: pb.StorageBackend_LOCAL,
		},
	})
	suite.NotNil(err)
	suite.Equal(false, result)
	stubClient.AssertExpectations(suite.T())
}

func (suite *ContainerTestSuite) TestCanCreateStudentVolumeUnknown() {
	stubClient := new(testingCreateStudentVolumeDockerClient)
	stubClient.AssertNotCalled(suite.T(), "ServiceList", mock.Anything, mock.Anything)
	result, err := canCreateStudentVolume(stubClient, &pb.ContainerRequest{
		UserID: "1",
		Options: &pb.ContainerRequestOptions{
			StorageBackend: 3,
		},
	})
	suite.NotNil(err)
	suite.Equal(false, result)
	stubClient.AssertExpectations(suite.T())
}

func (suite *ContainerTestSuite) TestBuildSmartChmodCommandsNonRecursive() {
	tmpDir, err := os.MkdirTemp("", "chmodtest-nr-*")
	suite.Require().NoError(err)
	defer os.RemoveAll(tmpDir)

	jupyterDir := filepath.Join(tmpDir, ".local", "share", "jupyter")
	testDir := filepath.Join(jupyterDir, "test")
	suite.Require().NoError(os.MkdirAll(testDir, 0o555))

	files := map[string]os.FileMode{
		filepath.Join(jupyterDir, "exec.py"):    0o555,
		filepath.Join(jupyterDir, "no_exec.py"): 0o444,
		filepath.Join(testDir, "exec.py"):       0o555,
		filepath.Join(testDir, "no_exec.py"):    0o444,
	}
	for path, mode := range files {
		suite.Require().NoError(os.WriteFile(path, []byte("print('hi')"), mode))
	}

	mode := uint32(777)
	pattern := "*/.local/share/jupyter"

	cmds := buildChmodCommandsToApplyExecuteOnlyToFolders(tmpDir, pattern, mode, false)
	for _, cmd := range cmds {
		suite.Require().NoError(exec.Command("bash", "-c", cmd).Run(), cmd)
	}

	info, err := os.Stat(jupyterDir)
	suite.Require().NoError(err)
	suite.Equal(os.FileMode(0o777), info.Mode().Perm(), "jupyter dir should be 777")

	info, _ = os.Stat(filepath.Join(jupyterDir, "exec.py"))
	suite.Equal(os.FileMode(0o555), info.Mode().Perm(), "exec.py unchanged in non-recursive")
	info, _ = os.Stat(filepath.Join(jupyterDir, "no_exec.py"))
	suite.Equal(os.FileMode(0o444), info.Mode().Perm(), "no_exec.py unchanged in non-recursive")

	info, _ = os.Stat(testDir)
	suite.Equal(os.FileMode(0o555), info.Mode().Perm(), "testDir unchanged in non-recursive")
}

func (suite *ContainerTestSuite) TestBuildSmartChmodCommandsRecursive() {
	tmpDir, err := os.MkdirTemp("", "chmodtest-r-*")
	suite.Require().NoError(err)
	defer os.RemoveAll(tmpDir)

	jupyterDir := filepath.Join(tmpDir, ".local", "share", "jupyter")
	testDir := filepath.Join(jupyterDir, "test")
	suite.Require().NoError(os.MkdirAll(testDir, 0o555))

	files := map[string]os.FileMode{
		filepath.Join(jupyterDir, "exec.py"):    0o555,
		filepath.Join(jupyterDir, "no_exec.py"): 0o444,
		filepath.Join(testDir, "exec.py"):       0o555,
		filepath.Join(testDir, "no_exec.py"):    0o444,
	}
	for path, mode := range files {
		suite.Require().NoError(os.WriteFile(path, []byte("print('hi')"), mode))
	}

	mode := uint32(777)
	pattern := "*/.local/share/jupyter"

	cmds := buildChmodCommandsToApplyExecuteOnlyToFolders(tmpDir, pattern, mode, true)
	for _, cmd := range cmds {
		suite.Require().NoError(exec.Command("bash", "-c", cmd).Run(), cmd)
	}

	checks := map[string]os.FileMode{
		jupyterDir:                              0o777,
		filepath.Join(jupyterDir, "exec.py"):    0o777,
		filepath.Join(jupyterDir, "no_exec.py"): 0o666,
		testDir:                                 0o777,
		filepath.Join(testDir, "exec.py"):       0o777,
		filepath.Join(testDir, "no_exec.py"):    0o666,
	}

	for path, expectedPerm := range checks {
		info, err := os.Stat(path)
		suite.Require().NoError(err)
		suite.Equal(expectedPerm, info.Mode().Perm(), "path: %s", path)
	}
}

func (suite *ContainerTestSuite) TestBuildSmartChmodCommandsWithFolderPatternNonRecursive() {
	tmpDir, err := os.MkdirTemp("", "chmodtest2-nr-*")
	suite.Require().NoError(err)
	defer os.RemoveAll(tmpDir)

	parentDir := filepath.Join(tmpDir, "folder")
	testDir := filepath.Join(parentDir, "test")
	innerFolder := filepath.Join(testDir, "folder")

	for _, dir := range []string{parentDir, testDir, innerFolder} {
		suite.Require().NoError(os.MkdirAll(dir, 0o555))
	}

	files := map[string]os.FileMode{
		filepath.Join(parentDir, "exec.py"):      0o555,
		filepath.Join(parentDir, "no_exec.py"):   0o444,
		filepath.Join(testDir, "exec.py"):        0o555,
		filepath.Join(testDir, "no_exec.py"):     0o444,
		filepath.Join(innerFolder, "exec.py"):    0o555,
		filepath.Join(innerFolder, "no_exec.py"): 0o444,
	}
	for path, mode := range files {
		suite.Require().NoError(os.WriteFile(path, []byte("print('hi')"), mode))
	}

	mode := uint32(777)
	pattern := "*/folder"

	cmds := buildChmodCommandsToApplyExecuteOnlyToFolders(tmpDir, pattern, mode, false)
	for _, cmd := range cmds {
		suite.Require().NoError(exec.Command("bash", "-c", cmd).Run(), cmd)
	}

	info, _ := os.Stat(parentDir)
	suite.Equal(os.FileMode(0o777), info.Mode().Perm(), "parentDir should be 777")

	info, _ = os.Stat(testDir)
	suite.Equal(os.FileMode(0o555), info.Mode().Perm(), "testDir unchanged in non-recursive")

	info, _ = os.Stat(innerFolder)
	suite.Equal(os.FileMode(0o777), info.Mode().Perm(), "innerFolder should be 777")

	for path, expected := range files {
		info, _ := os.Stat(path)
		suite.Equal(expected, info.Mode().Perm(), "file unchanged in non-recursive: %s", path)
	}
}

func (suite *ContainerTestSuite) TestBuildSmartChmodCommandsWithFolderPatternRecursive() {
	tmpDir, err := os.MkdirTemp("", "chmodtest2-r-*")
	suite.Require().NoError(err)
	defer os.RemoveAll(tmpDir)

	parentDir := filepath.Join(tmpDir, "folder")
	testDir := filepath.Join(parentDir, "test")
	innerFolder := filepath.Join(testDir, "folder")

	for _, dir := range []string{parentDir, testDir, innerFolder} {
		suite.Require().NoError(os.MkdirAll(dir, 0o555))
	}

	files := map[string]os.FileMode{
		filepath.Join(parentDir, "exec.py"):      0o555,
		filepath.Join(parentDir, "no_exec.py"):   0o444,
		filepath.Join(testDir, "exec.py"):        0o555,
		filepath.Join(testDir, "no_exec.py"):     0o444,
		filepath.Join(innerFolder, "exec.py"):    0o555,
		filepath.Join(innerFolder, "no_exec.py"): 0o444,
	}
	for path, mode := range files {
		suite.Require().NoError(os.WriteFile(path, []byte("print('hi')"), mode))
	}

	mode := uint32(777)
	pattern := "*/folder"

	cmds := buildChmodCommandsToApplyExecuteOnlyToFolders(tmpDir, pattern, mode, true)
	for _, cmd := range cmds {
		suite.Require().NoError(exec.Command("bash", "-c", cmd).Run(), cmd)
	}

	checks := map[string]os.FileMode{
		parentDir:                                0o777,
		filepath.Join(parentDir, "exec.py"):      0o777,
		filepath.Join(parentDir, "no_exec.py"):   0o666,
		testDir:                                  0o777,
		filepath.Join(testDir, "exec.py"):        0o777,
		filepath.Join(testDir, "no_exec.py"):     0o666,
		innerFolder:                              0o777,
		filepath.Join(innerFolder, "exec.py"):    0o777,
		filepath.Join(innerFolder, "no_exec.py"): 0o666,
	}

	for path, expected := range checks {
		info, err := os.Stat(path)
		suite.Require().NoError(err)
		suite.Equal(expected, info.Mode().Perm(), "path: %s", path)
	}
}

func (suite *ContainerTestSuite) TestRunUser() {
	for _, valid := range []string{"", "1000", "1000:100", "57439:57439"} {
		runUid, err := runUser(&pb.ContainerRequestOptions{RunUid: valid})
		suite.NoError(err, valid)
		suite.Equal(valid, runUid)
	}
	for _, invalid := range []string{"0", "0:0", "1000:0", "01000", "1000:", "1000:100:", "abc", "1000; reboot"} {
		_, err := runUser(&pb.ContainerRequestOptions{RunUid: invalid})
		suite.Error(err, invalid)
	}

	runUid, err := runUser(nil)
	suite.NoError(err)
	suite.Equal("", runUid)
}

func (suite *ContainerTestSuite) TestStudentContainerSpecUser() {
	response := &pb.ContainerResponse{
		ImageID:              "image",
		AuthenticationMethod: &pb.ContainerResponse_UserPassword{UserPassword: &pb.UserPasswordMethod{}},
	}

	suite.Equal("", buildStudentContainerSpec(response, nil, nil, "", nil).User)
	suite.Equal("1000:100", buildStudentContainerSpec(response, nil, nil, "1000:100", nil).User)
}

func (suite *ContainerTestSuite) TestVolumeInitCommandEmptyWithoutRowsOrRunUid() {
	suite.Equal("", buildVolumeInitCommand(nil, "57439", ""))
}

func (suite *ContainerTestSuite) TestVolumeInitCommandRunUidWithoutRows() {
	cmd := buildVolumeInitCommand(nil, "", "1000:100")

	suite.Equal(
		`{ find /student_volume -maxdepth 1 \( ! -user 1000 -o ! -group 100 \) -exec chown -h 1000:100 {} + 2>/tmp/volume-init-err || `+
			`{ rc=$?; echo "volume-init refused: root chown exit $rc: $(head -n 1 /tmp/volume-init-err)"; }; } && `+
			`({ timeout 120 find /student_volume \( ! -user 1000 -o ! -group 100 \) -print0 2>/tmp/walk-err; echo $? >/tmp/walk-exit; } | `+
			`xargs -0 -r -n 256 -P 8 chown -h 1000:100 2>/dev/null; rc=$?; `+
			`echo "volume-init walk: find exit $(cat /tmp/walk-exit), xargs exit $rc: $(head -n 1 /tmp/walk-err)")`,
		cmd,
	)
}

func (suite *ContainerTestSuite) TestVolumeInitWalkCapFromConfig() {
	saved := c.VolumeInitWalkSeconds
	defer func() { c.VolumeInitWalkSeconds = saved }()

	c.VolumeInitWalkSeconds = 30
	suite.Contains(buildVolumeInitCommand(nil, "", "1000:100"), "timeout 30 find ")

	for _, invalid := range []int{0, -5} {
		c.VolumeInitWalkSeconds = invalid
		suite.Contains(buildVolumeInitCommand(nil, "", "1000:100"), "timeout 120 find ", "value %d", invalid)
	}
}

func (suite *ContainerTestSuite) TestVolumeInitWalkResult() {
	walk, capHit := volumeInitWalkResult("Terminated\nvolume-init walk: find exit 143, xargs exit 0\n")
	suite.Equal("143, xargs exit 0", walk)
	suite.True(capHit)

	walk, capHit = volumeInitWalkResult("volume-init walk: find exit 124, xargs exit 0")
	suite.Equal("124, xargs exit 0", walk)
	suite.True(capHit)

	walk, capHit = volumeInitWalkResult("volume-init walk: find exit 0, xargs exit 123")
	suite.Equal("0, xargs exit 123", walk)
	suite.False(capHit)

	walk, capHit = volumeInitWalkResult("chmod: /student_volume/x: Operation not permitted")
	suite.Equal("", walk)
	suite.False(capHit)
}

func (suite *ContainerTestSuite) TestVolumeInitCommandRunUidWithoutGid() {
	cmd := buildVolumeInitCommand(nil, "", "1000")

	suite.Contains(cmd, "! -user 1000 -o ! -group 1000")
	suite.Contains(cmd, "chown -h 1000:1000 ")
	suite.NotContains(cmd, "1000: ")
}

func (suite *ContainerTestSuite) TestVolumeInitCommandRowsWithoutRunUid() {
	paths := []*pb.Path{{Value: "*/.cache", Recursive: true, Permissions: 777, ChangeOwner: true}}

	cmd := buildVolumeInitCommand(paths, "57439", "")

	suite.Contains(cmd, `-exec chown -R 57439: {} +`)
	suite.NotContains(cmd, "chown -h")
	suite.NotContains(cmd, "timeout")
}

func (suite *ContainerTestSuite) TestVolumeInitCommandRunUidSkipsChangeOwnerChown() {
	paths := []*pb.Path{{Value: "*/.cache", Recursive: true, Permissions: 777, ChangeOwner: true}}

	cmd := buildVolumeInitCommand(paths, "57439", "1000:100")

	suite.Contains(cmd, "chown -h 1000:100")
	suite.Contains(cmd, "chmod 777")
	suite.NotContains(cmd, "57439")
	suite.Less(strings.Index(cmd, "timeout 120"), strings.Index(cmd, "chmod"), "ownership walk runs before the chmod rows")
}

// runVolumeInit runs a volume-init command on dir instead of the student volume.
// Each tool in refused is replaced by a stub that prints an error and exits 1,
// as a chown or chmod the volume refuses would.
func runVolumeInit(suite *ContainerTestSuite, cmd, dir string, refused ...string) (string, error) {
	stubs := suite.T().TempDir()
	for _, tool := range refused {
		stub := "#!/bin/sh\necho \"" + tool + ": refused by test stub\" >&2\nexit 1\n"
		suite.Require().NoError(os.WriteFile(filepath.Join(stubs, tool), []byte(stub), 0o755))
	}
	run := exec.Command("sh", "-c", strings.ReplaceAll(cmd, MOUNT_TARGET, dir))
	run.Env = append(os.Environ(), "PATH="+stubs+":"+os.Getenv("PATH"))
	out, err := run.CombinedOutput()
	return string(out), err
}

func (suite *ContainerTestSuite) TestVolumeInitRefusedRootChownDoesNotStopTheRest() {
	dir := suite.T().TempDir()
	cache := filepath.Join(dir, ".cache")
	suite.Require().NoError(os.MkdirAll(cache, 0o555))
	paths := []*pb.Path{{Value: "*/.cache", Recursive: true, Permissions: 777}}

	out, err := runVolumeInit(suite, buildVolumeInitCommand(paths, "", "4242:4242"), dir, "chown")

	suite.NoError(err, out)
	suite.Contains(out, "volume-init refused: root chown exit 1: chown: refused by test stub")
	suite.Contains(out, volumeInitWalkMarker, "the walk still runs")
	info, statErr := os.Stat(cache)
	suite.Require().NoError(statErr)
	suite.Equal(os.FileMode(0o777), info.Mode().Perm(), "the chmod rows still run")
}

func (suite *ContainerTestSuite) TestVolumeInitRefusedChmodDoesNotStopLaterRows() {
	dir := suite.T().TempDir()
	suite.Require().NoError(os.MkdirAll(filepath.Join(dir, "a"), 0o755))
	suite.Require().NoError(os.MkdirAll(filepath.Join(dir, "b"), 0o755))
	suite.Require().NoError(os.WriteFile(filepath.Join(dir, "b", "f"), []byte("x"), 0o644))
	paths := []*pb.Path{
		{Value: "*/a", Recursive: false, Permissions: 777},
		{Value: "*/b", Recursive: true, Permissions: 777},
	}

	out, err := runVolumeInit(suite, buildVolumeInitCommand(paths, "", ""), dir, "chmod")

	suite.NoError(err, out)
	suite.Contains(out, "volume-init refused: chmod row 1 exit 1: chmod: refused by test stub")
	suite.Contains(out, "volume-init refused: chmod row 2 exit 1: chmod: refused by test stub")
}

func (suite *ContainerTestSuite) TestVolumeInitWithoutRefusalPrintsNoRefusedLine() {
	dir := suite.T().TempDir()
	suite.Require().NoError(os.MkdirAll(filepath.Join(dir, "b"), 0o755))
	paths := []*pb.Path{{Value: "*/b", Recursive: true, Permissions: 777}}

	out, err := runVolumeInit(suite, buildVolumeInitCommand(paths, "", ""), dir)

	suite.NoError(err, out)
	suite.NotContains(out, volumeInitRefusedMarker)
}

func (suite *ContainerTestSuite) TestChmodCommandsRunInBatches() {
	for _, recursive := range []bool{false, true} {
		for _, cmd := range buildChmodCommandsToApplyExecuteOnlyToFolders(MOUNT_TARGET, "*/b", 777, recursive) {
			suite.Contains(cmd, "{} +", cmd)
			suite.NotContains(cmd, `\;`, cmd)
		}
	}
}

func (suite *ContainerTestSuite) TestVolumeInitRefusals() {
	logs := "chmod: /student_volume/x: Operation not permitted\n" +
		"volume-init refused: root chown exit 1: chown: /student_volume/x: Operation not permitted\n" +
		"volume-init walk: find exit 0, xargs exit 123\n" +
		"volume-init refused: chmod row 2 exit 1: \n"

	suite.Equal([]string{
		"root chown exit 1: chown: /student_volume/x: Operation not permitted",
		"chmod row 2 exit 1:",
	}, volumeInitRefusals(logs))
	suite.Empty(volumeInitRefusals("volume-init walk: find exit 0, xargs exit 0\n"))
}

func (suite *ContainerTestSuite) TestVolumeInitNeedsAttention() {
	clean := "0, xargs exit 0"
	suite.False(volumeInitNeedsAttention(0, "", nil), "no walk")
	suite.False(volumeInitNeedsAttention(0, clean, nil), "clean walk")
	suite.False(volumeInitNeedsAttention(-1, clean, nil), "unknown exit code")
	suite.True(volumeInitNeedsAttention(1, clean, nil), "failed task")
	suite.True(volumeInitNeedsAttention(0, "143, xargs exit 0", nil), "walk cap hit")
	suite.True(volumeInitNeedsAttention(0, "0, xargs exit 123", nil), "chown refused in the walk")
	suite.True(volumeInitNeedsAttention(0, "1, xargs exit 0: find: /student_volume/x: Permission denied", nil), "unreadable directory")
	suite.True(volumeInitNeedsAttention(0, "garbage", nil), "walk result that does not parse")
	suite.True(volumeInitNeedsAttention(0, clean, []string{"root chown exit 1:"}), "refused step")
}

func (suite *ContainerTestSuite) TestVolumeInitWalkResultDropsEmptyErrorSuffix() {
	walk, capHit := volumeInitWalkResult("volume-init walk: find exit 0, xargs exit 0: \n")
	suite.Equal("0, xargs exit 0", walk)
	suite.False(capHit)

	walk, _ = volumeInitWalkResult("volume-init walk: find exit 1, xargs exit 0: find: /student_volume/x: Permission denied\n")
	suite.Equal("1, xargs exit 0: find: /student_volume/x: Permission denied", walk)
}

func (suite *ContainerTestSuite) TestVolumeInitRefusedWalkChownIsReported() {
	dir := suite.T().TempDir()
	suite.Require().NoError(os.MkdirAll(filepath.Join(dir, "deep", "deeper"), 0o755))

	out, err := runVolumeInit(suite, buildVolumeInitCommand(nil, "", "4242:4242"), dir, "chown")

	suite.NoError(err, out)
	walk, _ := volumeInitWalkResult(out)
	suite.True(volumeInitWalkFailed(walk), "walk %q", walk)
}

func (suite *ContainerTestSuite) TestVolumeInitRefusedChangeOwnerIsReported() {
	dir := suite.T().TempDir()
	suite.Require().NoError(os.MkdirAll(filepath.Join(dir, ".cache"), 0o755))
	paths := []*pb.Path{{Value: "*/.cache", Recursive: true, Permissions: 777, ChangeOwner: true}}

	out, err := runVolumeInit(suite, buildVolumeInitCommand(paths, "4242", ""), dir, "chown")

	suite.NoError(err, out)
	suite.Contains(out, "volume-init refused: change_owner row 1 exit 1: chown: refused by test stub")
}

func (suite *ContainerTestSuite) TestStudentNetworking() {
	savedOverlay, savedInternal := c.CaddyOverlayNetwork, c.CaddyInternalNetwork
	defer func() { c.CaddyOverlayNetwork, c.CaddyInternalNetwork = savedOverlay, savedInternal }()
	c.CaddyOverlayNetwork = "caddy-overlay"
	c.CaddyInternalNetwork = "caddy-internal"
	responsePorts := []*pb.ResponsePort{
		{PortToMap: 8888, MapTo: 10101, ConnexionType: "HTTP"},
		{PortToMap: 22, MapTo: 10102, ConnexionType: "SSH"},
	}

	for _, options := range []*pb.ContainerRequestOptions{nil, {}, {NoInternet: false}} {
		network, ports, err := studentNetworking(options, responsePorts)
		suite.NoError(err)
		suite.Equal("caddy-overlay", network)
		suite.Equal([]swarm.PortConfig{
			{TargetPort: 8888, PublishedPort: 10101, Protocol: swarm.PortConfigProtocolTCP},
			{TargetPort: 22, PublishedPort: 10102, Protocol: swarm.PortConfigProtocolTCP},
		}, ports)
	}

	network, ports, err := studentNetworking(&pb.ContainerRequestOptions{NoInternet: true}, responsePorts)
	suite.NoError(err)
	suite.Equal("caddy-internal", network)
	suite.Empty(ports)

	c.CaddyInternalNetwork = ""
	_, _, err = studentNetworking(&pb.ContainerRequestOptions{NoInternet: true}, responsePorts)
	suite.Error(err)
}

type fakeNetworkInspector struct {
	resource types.NetworkResource
	err      error
	// labs returned by ServiceList, for the subnets read back from running labs' labels
	labs []swarm.Service
}

func (f fakeNetworkInspector) ServiceList(ctx context.Context, options types.ServiceListOptions) ([]swarm.Service, error) {
	return f.labs, nil
}

func (f fakeNetworkInspector) NetworkInspect(ctx context.Context, networkID string, options types.NetworkInspectOptions) (types.NetworkResource, error) {
	return f.resource, f.err
}

func (suite *ContainerTestSuite) TestRequireInternalNetwork() {
	internal := types.NetworkResource{Internal: true}
	internal.IPAM.Config = []network.IPAMConfig{{Subnet: "192.168.128.0/18"}}
	subnets, err := requireInternalNetwork(fakeNetworkInspector{resource: internal}, "caddy-internal")
	suite.NoError(err)
	suite.Equal([]string{"192.168.128.0/18"}, subnets)
	_, err = requireInternalNetwork(fakeNetworkInspector{resource: types.NetworkResource{Internal: false}}, "caddy-overlay")
	suite.Error(err)
	_, err = requireInternalNetwork(fakeNetworkInspector{err: fmt.Errorf("no such network")}, "missing")
	suite.Error(err)
}

// The whole network side of a noInternet service spec: one network, the internal one, which is
// also the Caddy ingress network, and no published port.
func (suite *ContainerTestSuite) TestStudentServiceEndpointNoInternet() {
	savedOverlay, savedInternal := c.CaddyOverlayNetwork, c.CaddyInternalNetwork
	defer func() { c.CaddyOverlayNetwork, c.CaddyInternalNetwork = savedOverlay, savedInternal }()
	c.CaddyOverlayNetwork = "caddy-overlay"
	c.CaddyInternalNetwork = "caddy-internal"
	responsePorts := []*pb.ResponsePort{
		{PortToMap: 8888, ConnexionType: "HTTP", Hostname: "lab.example"},
		{PortToMap: 22, ConnexionType: "SSH"},
	}

	network, ports, err := studentNetworking(&pb.ContainerRequestOptions{NoInternet: true}, responsePorts)
	suite.Require().NoError(err)
	labels := map[string]string{}
	networks, endpoint := studentServiceEndpoint(labels, responsePorts, network, ports, nil)

	suite.Equal([]swarm.NetworkAttachmentConfig{{Target: "caddy-internal"}}, networks)
	suite.Empty(endpoint.Ports)
	suite.Equal("caddy-internal", labels["caddy_ingress_network"])
	suite.Equal("lab.example", labels[fmt.Sprintf(CADDY_KEY, 0)])
	suite.Equal("0", labels[fmt.Sprintf(PORT_TO_CADDY_INDEX_KEY, 8888)])
}

func (suite *ContainerTestSuite) TestStudentServiceEndpointWithInternet() {
	savedOverlay := c.CaddyOverlayNetwork
	defer func() { c.CaddyOverlayNetwork = savedOverlay }()
	c.CaddyOverlayNetwork = "caddy-overlay"
	responsePorts := []*pb.ResponsePort{{PortToMap: 8888, MapTo: 10101, ConnexionType: "HTTP", Hostname: "lab.example"}}

	network, ports, err := studentNetworking(nil, responsePorts)
	suite.Require().NoError(err)
	labels := map[string]string{}
	networks, endpoint := studentServiceEndpoint(labels, responsePorts, network, ports, nil)

	suite.Equal([]swarm.NetworkAttachmentConfig{{Target: "caddy-overlay"}}, networks)
	suite.Equal([]swarm.PortConfig{{TargetPort: 8888, PublishedPort: 10101, Protocol: swarm.PortConfigProtocolTCP}}, endpoint.Ports)
	suite.Equal("caddy-overlay", labels["caddy_ingress_network"])
	suite.NotContains(labels, fmt.Sprintf(CADDY_FROM_INTERNAL_MATCHER_KEY, 0))
	suite.NotContains(labels, fmt.Sprintf(CADDY_FROM_INTERNAL_RESPOND_KEY, 0))
}

// Every HTTP site, of a lab with or without internet, refuses requests from the internal overlay:
// code in a noInternet lab must not use Caddy to reach another lab.
func (suite *ContainerTestSuite) TestStudentServiceEndpointRefusesInternalSubnets() {
	responsePorts := []*pb.ResponsePort{
		{PortToMap: 8888, MapTo: 10101, ConnexionType: "HTTP", Hostname: "lab.example"},
		{PortToMap: 22, MapTo: 10102, ConnexionType: "SSH"},
		{PortToMap: 6080, MapTo: 10103, ConnexionType: "HTTP", Hostname: "vnc.example"},
	}
	labels := map[string]string{}
	studentServiceEndpoint(labels, responsePorts, "caddy-overlay", nil, []string{"192.168.128.0/18", "fd00::/64"})

	for index := 0; index < 2; index++ {
		suite.Equal("192.168.128.0/18 fd00::/64", labels[fmt.Sprintf(CADDY_FROM_INTERNAL_MATCHER_KEY, index)])
		suite.Equal("@from_internal 403", labels[fmt.Sprintf(CADDY_FROM_INTERNAL_RESPOND_KEY, index)])
	}
	suite.NotContains(labels, fmt.Sprintf(CADDY_FROM_INTERNAL_MATCHER_KEY, 2))
}

func (suite *ContainerTestSuite) TestInternalNetworkSubnets() {
	withSubnets := types.NetworkResource{Internal: true}
	withSubnets.IPAM.Config = []network.IPAMConfig{{Subnet: "192.168.128.0/18"}, {Subnet: ""}}
	subnets, err := internalNetworkSubnets(fakeNetworkInspector{resource: withSubnets}, "caddy-internal")
	suite.Require().NoError(err)
	suite.Equal([]string{"192.168.128.0/18"}, subnets)

	_, err = internalNetworkSubnets(fakeNetworkInspector{resource: types.NetworkResource{Internal: true}}, "caddy-internal")
	suite.Error(err)
	_, err = internalNetworkSubnets(fakeNetworkInspector{err: fmt.Errorf("no such network")}, "missing")
	suite.Error(err)
}

// No internal network configured (CS): no refusal, no Docker call. A lookup failure never blocks
// an ordinary lab: it starts without the refusal.
func (suite *ContainerTestSuite) TestRefusedSubnets() {
	savedInternal := c.CaddyInternalNetwork
	defer func() { c.CaddyInternalNetwork = savedInternal }()

	rememberSubnets("", nil)

	c.CaddyInternalNetwork = ""
	suite.Nil(refusedSubnets(fakeNetworkInspector{err: fmt.Errorf("must not be called")}))

	c.CaddyInternalNetwork = "caddy-internal"
	suite.Nil(refusedSubnets(fakeNetworkInspector{err: fmt.Errorf("no such network")}))
	withSubnet := types.NetworkResource{Internal: true}
	withSubnet.IPAM.Config = []network.IPAMConfig{{Subnet: "192.168.128.0/18"}}
	suite.Equal([]string{"192.168.128.0/18"}, refusedSubnets(fakeNetworkInspector{resource: withSubnet}))
	// Once read, a failed inspect falls back to the last subnets.
	suite.Equal([]string{"192.168.128.0/18"}, refusedSubnets(fakeNetworkInspector{err: fmt.Errorf("daemon busy")}))
	rememberSubnets("", nil)
}

func (suite *ContainerTestSuite) TestApplyRefusalLabels() {
	labels := map[string]string{
		fmt.Sprintf(CADDY_KEY, 0):                  "lab.example",
		fmt.Sprintf(CADDY_REVERSE_PROXY_KEY, 0):    "{{ upstreams 8888 }}",
		fmt.Sprintf(PORT_TO_CADDY_INDEX_KEY, 8888): "0",
		fmt.Sprintf(CADDY_KEY, 1):                  "vnc.example",
		fmt.Sprintf(PORT_TO_CADDY_INDEX_KEY, 6080): "1",
		"caddy_ingress_network":                    "caddy-overlay",
	}
	suite.True(applyRefusalLabels(labels, []string{"192.168.128.0/18"}))
	for index := 0; index < 2; index++ {
		suite.Equal("192.168.128.0/18", labels[fmt.Sprintf(CADDY_FROM_INTERNAL_MATCHER_KEY, index)])
		suite.Equal("@from_internal 403", labels[fmt.Sprintf(CADDY_FROM_INTERNAL_RESPOND_KEY, index)])
	}
	// Already set: nothing to update.
	suite.False(applyRefusalLabels(labels, []string{"192.168.128.0/18"}))
	// No subnet known: nothing written.
	suite.False(applyRefusalLabels(map[string]string{fmt.Sprintf(PORT_TO_CADDY_INDEX_KEY, 8888): "0", fmt.Sprintf(CADDY_KEY, 0): "x"}, nil))
	// Labels the Go API did not write (no port_<n>_caddy_index) are left alone.
	other := map[string]string{fmt.Sprintf(CADDY_KEY, 0): "(default_response)", "caddy_0.respond": "410"}
	suite.False(applyRefusalLabels(other, []string{"192.168.128.0/18"}))
	suite.Equal("410", other["caddy_0.respond"])
}

type fakeRefusalClient struct {
	fakeNetworkInspector
	services []swarm.Service
	updated  map[string]swarm.ServiceSpec
	failOn   string
	goneOn   string
}

// Like Docker: a list returns copies, an update persists, a failed update changes nothing.
func (f *fakeRefusalClient) ServiceList(ctx context.Context, options types.ServiceListOptions) ([]swarm.Service, error) {
	copies := make([]swarm.Service, 0, len(f.services))
	for _, service := range f.services {
		labels := map[string]string{}
		for key, value := range service.Spec.Labels {
			labels[key] = value
		}
		service.Spec.Labels = labels
		copies = append(copies, service)
	}
	return copies, nil
}

func (f *fakeRefusalClient) ServiceUpdate(ctx context.Context, serviceID string, version swarm.Version, service swarm.ServiceSpec, options types.ServiceUpdateOptions) (types.ServiceUpdateResponse, error) {
	if serviceID == f.failOn {
		return types.ServiceUpdateResponse{}, fmt.Errorf("update out of sequence")
	}
	if serviceID == f.goneOn {
		return types.ServiceUpdateResponse{}, errdefs.NotFound(fmt.Errorf("service %s not found", serviceID))
	}
	f.updated[serviceID] = service
	for i := range f.services {
		if f.services[i].ID == serviceID {
			f.services[i].Spec = service
		}
	}
	return types.ServiceUpdateResponse{}, nil
}

// Labs started before the refusal existed get it by a label-only update; labs that have it and
// a network-less config are left alone; a failed update does not stop the pass.
func (suite *ContainerTestSuite) TestReconcileInternalRefusal() {
	savedInternal := c.CaddyInternalNetwork
	defer func() { c.CaddyInternalNetwork = savedInternal; rememberSubnets("", nil) }()
	internal := types.NetworkResource{Internal: true}
	internal.IPAM.Config = []network.IPAMConfig{{Subnet: "192.168.128.0/18"}}
	lab := func(id string, withRefusal bool) swarm.Service {
		labels := map[string]string{
			fmt.Sprintf(CADDY_KEY, 0):                  id + ".example",
			fmt.Sprintf(PORT_TO_CADDY_INDEX_KEY, 8888): "0",
			"caddy_ingress_network":                    "caddy-overlay",
		}
		if withRefusal {
			labels[fmt.Sprintf(CADDY_FROM_INTERNAL_MATCHER_KEY, 0)] = "192.168.128.0/18"
			labels[fmt.Sprintf(CADDY_FROM_INTERNAL_RESPOND_KEY, 0)] = "@from_internal 403"
		}
		service := swarm.Service{ID: id}
		service.Spec.Name = id
		service.Spec.Labels = labels
		return service
	}
	client := &fakeRefusalClient{
		fakeNetworkInspector: fakeNetworkInspector{resource: internal},
		services:             []swarm.Service{lab("old", false), lab("new", true), lab("busy", false), lab("gone", false)},
		updated:              map[string]swarm.ServiceSpec{},
		failOn:               "busy",
		goneOn:               "gone",
	}

	refusalComplete.Store(false)
	defer refusalComplete.Store(false)

	c.CaddyInternalNetwork = ""
	reconcileInternalRefusal(client)
	suite.Empty(client.updated)

	c.CaddyInternalNetwork = "caddy-internal"
	reconcileInternalRefusal(client)
	suite.Len(client.updated, 1)
	suite.Equal("@from_internal 403", client.updated["old"].Labels[fmt.Sprintf(CADDY_FROM_INTERNAL_RESPOND_KEY, 0)])
	suite.Equal("192.168.128.0/18", client.updated["old"].Labels[fmt.Sprintf(CADDY_FROM_INTERNAL_MATCHER_KEY, 0)])
	// One update failed (the removed lab does not count): exam labs stay refused.
	suite.False(refusalComplete.Load())
	suite.Error(requireRefusalComplete())

	// The next pass adds the missing labels, but Caddy has not reloaded yet: still refused.
	client.failOn = ""
	client.goneOn = ""
	client.services = client.services[:3]
	reconcileInternalRefusal(client)
	suite.Contains(client.updated, "busy")
	suite.False(refusalComplete.Load())

	// A pass with nothing left to add opens the gate.
	reconcileInternalRefusal(client)
	suite.True(refusalComplete.Load())
	suite.NoError(requireRefusalComplete())

	// A lab start without the refusal closes it; a pass while that start is pending does not
	// reopen it, nor does its end; the first pass after its service exists does.
	end := beginUnprotectedStart()
	suite.Error(requireRefusalComplete())
	reconcileInternalRefusal(client)
	suite.False(refusalComplete.Load())
	suite.Error(requireRefusalComplete())
	end()
	suite.Error(requireRefusalComplete())
	reconcileInternalRefusal(client)
	suite.NoError(requireRefusalComplete())

	// After a Go API restart (empty cache) with the network unreadable, the subnets come back
	// from the running labs' refusal labels.
	rememberSubnets("", nil)
	client.fakeNetworkInspector = fakeNetworkInspector{err: fmt.Errorf("daemon busy")}
	reconcileInternalRefusal(client)
	suite.True(refusalComplete.Load())
	suite.Equal([]string{"192.168.128.0/18"}, cachedSubnets("caddy-internal"))

	// Unreadable network, nothing cached and no lab carrying the labels: not complete.
	rememberSubnets("", nil)
	client.services = nil
	reconcileInternalRefusal(client)
	suite.False(refusalComplete.Load())
}

// A lab start after a Go API restart with the network unreadable reads the subnets back from a
// running lab's labels instead of starting without the refusal.
func (suite *ContainerTestSuite) TestRefusedSubnetsFromLabLabels() {
	savedInternal := c.CaddyInternalNetwork
	defer func() { c.CaddyInternalNetwork = savedInternal; rememberSubnets("", nil) }()
	c.CaddyInternalNetwork = "caddy-internal"
	rememberSubnets("", nil)
	running := swarm.Service{}
	running.Spec.Labels = map[string]string{
		"caddy_ingress_network":                         "caddy-overlay",
		fmt.Sprintf(CADDY_FROM_INTERNAL_MATCHER_KEY, 0): "192.168.128.0/18 fd00::/64",
	}
	inspector := fakeNetworkInspector{err: fmt.Errorf("daemon busy"), labs: []swarm.Service{running}}
	suite.Equal([]string{"192.168.128.0/18", "fd00::/64"}, refusedSubnets(inspector))
}

// A lab whose unprotected start begins and ends (service created) while a pass runs may not be in
// the pass's service list: the pass must not report complete.
func (suite *ContainerTestSuite) TestReconcileMissDuringPass() {
	savedInternal := c.CaddyInternalNetwork
	defer func() { c.CaddyInternalNetwork = savedInternal; rememberSubnets("", nil); refusalComplete.Store(false) }()
	c.CaddyInternalNetwork = "caddy-internal"
	internal := types.NetworkResource{Internal: true}
	internal.IPAM.Config = []network.IPAMConfig{{Subnet: "192.168.128.0/18"}}
	client := &missDuringListClient{fakeRefusalClient: fakeRefusalClient{
		fakeNetworkInspector: fakeNetworkInspector{resource: internal},
		updated:              map[string]swarm.ServiceSpec{},
	}}
	reconcileInternalRefusal(client)
	suite.False(refusalComplete.Load())
}

type missDuringListClient struct {
	fakeRefusalClient
}

func (f *missDuringListClient) ServiceList(ctx context.Context, options types.ServiceListOptions) ([]swarm.Service, error) {
	end := beginUnprotectedStart()
	end()
	return nil, nil
}

func (suite *ContainerTestSuite) TestRestoreUnpublishedHostnames() {
	labels := map[string]string{
		fmt.Sprintf(PORT_TO_CADDY_INDEX_KEY, 8888): "1",
		fmt.Sprintf(CADDY_KEY, 0):                  "other.example",
		fmt.Sprintf(CADDY_KEY, 1):                  "lab.example",
		fmt.Sprintf(PORT_TO_CADDY_INDEX_KEY, 9999): "x",
	}
	mapPorts := map[uint32]*pb.ResponsePort{
		8888: {PortToMap: 8888, ConnexionType: "HTTP"},
		8080: {PortToMap: 8080, ConnexionType: "HTTP"},
		9999: {PortToMap: 9999, ConnexionType: "HTTP"},
		22:   {PortToMap: 22, ConnexionType: "SSH"},
		7000: {PortToMap: 7000, ConnexionType: "HTTP", Hostname: "published.example"},
	}

	restoreUnpublishedHostnames(mapPorts, labels)

	suite.Equal("lab.example", mapPorts[8888].Hostname)
	suite.Equal("", mapPorts[8080].Hostname, "no index label")
	suite.Equal("", mapPorts[9999].Hostname, "bad index label")
	suite.Equal("", mapPorts[22].Hostname, "not HTTP")
	suite.Equal("published.example", mapPorts[7000].Hostname, "already set")
}

func TestContainerSuite(t *testing.T) {
	suite.Run(t, new(ContainerTestSuite))
}
