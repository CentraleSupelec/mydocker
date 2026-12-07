package main

import (
	"context"
	"errors"
	"testing"

	pb "github.com/centralesupelec/mydocker/docker-api/protobuf"
	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/swarm"
	"github.com/docker/docker/errdefs"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
)

// A stop request has to find the live build container, kill it, and say what happened without
// failing as a call: the back marks the build failed whatever the answer is. The build container
// is the swarm service created by doDockerImageBuild, found by the label that carries the build id.

type stopBuildDockerClient struct {
	mock.Mock
	dockerImageBuilderDockerClient
}

func (s *stopBuildDockerClient) ServiceList(ctx context.Context, options types.ServiceListOptions) ([]swarm.Service, error) {
	args := s.Called(ctx, options)
	return args.Get(0).([]swarm.Service), args.Error(1)
}

func (s *stopBuildDockerClient) ServiceRemove(ctx context.Context, serviceID string) error {
	args := s.Called(ctx, serviceID)
	return args.Error(0)
}

func (s *stopBuildDockerClient) ServiceCreate(
	ctx context.Context, service swarm.ServiceSpec, options types.ServiceCreateOptions,
) (types.ServiceCreateResponse, error) {
	args := s.Called(ctx, service, options)
	return args.Get(0).(types.ServiceCreateResponse), args.Error(1)
}

func (s *stopBuildDockerClient) TaskList(ctx context.Context, options types.TaskListOptions) ([]swarm.Task, error) {
	args := s.Called(ctx, options)
	return args.Get(0).([]swarm.Task), args.Error(1)
}

func (s *stopBuildDockerClient) Info(ctx context.Context) (types.Info, error) {
	args := s.Called(ctx)
	return args.Get(0).(types.Info), args.Error(1)
}

func (s *stopBuildDockerClient) VolumeRemove(ctx context.Context, volumeID string, force bool) error {
	args := s.Called(ctx, volumeID, force)
	return args.Error(0)
}

func newStopBuildDockerClient(t *testing.T) *stopBuildDockerClient {
	client := new(stopBuildDockerClient)
	// With a test set, an unexpected call fails this test instead of panicking the whole binary.
	client.Test(t)
	return client
}

func buildService(serviceID string, buildId string) swarm.Service {
	return swarm.Service{
		ID: serviceID,
		Spec: swarm.ServiceSpec{
			Annotations: swarm.Annotations{
				Name:   "svc-" + serviceID,
				Labels: map[string]string{"mydocker.oneshot": "true", "mydocker.build.id": buildId},
			},
		},
	}
}

// listsServicesWithBuildId matches a ServiceList whose label filter is exactly
// mydocker.build.id=<buildId>: a filter on the key alone would match every build.
func listsServicesWithBuildId(buildId string) interface{} {
	return mock.MatchedBy(func(options types.ServiceListOptions) bool {
		labels := options.Filters.Get("label")
		return len(labels) == 1 && labels[0] == "mydocker.build.id="+buildId
	})
}

func TestStopBuildRemovesOnlyTheServicesCarryingTheBuildId(t *testing.T) {
	client := newStopBuildDockerClient(t)
	// The fake ignores the filter, as a real daemon never would: stopBuild must still not touch a
	// service whose label says another build.
	client.On("ServiceList", mock.Anything, listsServicesWithBuildId("42")).
		Return([]swarm.Service{buildService("idA", "42"), buildService("idB", "43")}, nil).Once()
	client.On("ServiceRemove", mock.Anything, "idA").Return(nil).Once()
	builder := newDockerImageBuilder(client, nil)

	stopped, err := builder.stopBuild(context.Background(), "42")

	assert.Nil(t, err)
	assert.True(t, stopped)
	client.AssertExpectations(t)
	client.AssertNotCalled(t, "ServiceRemove", mock.Anything, "idB")
}

func TestStopDockerImageBuildAnswersStoppedWhenAServiceWasRemoved(t *testing.T) {
	client := newStopBuildDockerClient(t)
	client.On("ServiceList", mock.Anything, listsServicesWithBuildId("42")).
		Return([]swarm.Service{buildService("idA", "42")}, nil).Once()
	client.On("ServiceRemove", mock.Anything, "idA").Return(nil).Once()

	response := stopDockerImageBuild(context.Background(), client, "42")

	assert.Equal(t, &pb.StopDockerImageBuildResponse{BuildId: "42", Stopped: true}, response)
	client.AssertExpectations(t)
}

func TestStopDockerImageBuildAnswersNotStoppedWithoutErrorWhenNoServiceExists(t *testing.T) {
	client := newStopBuildDockerClient(t)
	client.On("ServiceList", mock.Anything, listsServicesWithBuildId("42")).
		Return([]swarm.Service{}, nil).Once()

	response := stopDockerImageBuild(context.Background(), client, "42")

	assert.Equal(t, &pb.StopDockerImageBuildResponse{BuildId: "42", Stopped: false, Error: ""}, response)
	client.AssertExpectations(t)
	client.AssertNotCalled(t, "ServiceRemove", mock.Anything, mock.Anything)
}

func TestStopDockerImageBuildAnswersNotStoppedWithoutErrorWhenTheServiceVanishes(t *testing.T) {
	client := newStopBuildDockerClient(t)
	client.On("ServiceList", mock.Anything, listsServicesWithBuildId("42")).
		Return([]swarm.Service{buildService("idA", "42")}, nil).Once()
	client.On("ServiceRemove", mock.Anything, "idA").
		Return(errdefs.NotFound(errors.New("service idA not found"))).Once()

	response := stopDockerImageBuild(context.Background(), client, "42")

	assert.Equal(t, &pb.StopDockerImageBuildResponse{BuildId: "42", Stopped: false, Error: ""}, response)
	client.AssertExpectations(t)
}

func TestStopDockerImageBuildReportsADockerFailureInTheErrorField(t *testing.T) {
	client := newStopBuildDockerClient(t)
	client.On("ServiceList", mock.Anything, listsServicesWithBuildId("42")).
		Return([]swarm.Service{buildService("idA", "42")}, nil).Once()
	client.On("ServiceRemove", mock.Anything, "idA").
		Return(errors.New("daemon unreachable")).Once()

	response := stopDockerImageBuild(context.Background(), client, "42")

	assert.Equal(t, "42", response.GetBuildId())
	assert.False(t, response.GetStopped())
	assert.Contains(t, response.GetError(), "daemon unreachable")
	client.AssertExpectations(t)
}

func TestStopDockerImageBuildWithAnEmptyIdRemovesNothing(t *testing.T) {
	client := newStopBuildDockerClient(t)

	response := stopDockerImageBuild(context.Background(), client, "")

	assert.False(t, response.GetStopped())
	assert.NotEmpty(t, response.GetError())
	client.AssertNotCalled(t, "ServiceList", mock.Anything, mock.Anything)
	client.AssertNotCalled(t, "ServiceRemove", mock.Anything, mock.Anything)
}

func TestDoDockerImageBuildLabelsTheServiceWithTheBuildId(t *testing.T) {
	client := newStopBuildDockerClient(t)
	client.On("Info", mock.Anything).Return(types.Info{}, errors.New("no swarm info"))
	var created swarm.ServiceSpec
	client.On("ServiceCreate", mock.Anything, mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) { created = args.Get(1).(swarm.ServiceSpec) }).
		Return(types.ServiceCreateResponse{}, errors.New("create refused")).Once()
	builder := newDockerImageBuilder(client, nil)

	err := builder.doDockerImageBuild("volume_build_42_x", "registry/dev/img:42", "42", make(chan *pb.DockerImageResponse, 1))

	assert.NotNil(t, err)
	assert.Equal(t, "42", created.Annotations.Labels["mydocker.build.id"])
	// The reaper keys on this one: the new label must not replace it.
	assert.Equal(t, "true", created.Annotations.Labels["mydocker.oneshot"])
}

// Once a stop has removed the service, the task list of that service answers "not found". The
// build must end there, and it must end like a failed build: the volume made for it is removed.
func TestDoDockerImageBuildRemovesTheVolumeWhenTheServiceIsGone(t *testing.T) {
	client := newStopBuildDockerClient(t)
	client.On("Info", mock.Anything).Return(types.Info{}, errors.New("no swarm info"))
	client.On("ServiceCreate", mock.Anything, mock.Anything, mock.Anything).
		Return(types.ServiceCreateResponse{ID: "svc-1"}, nil).Once()
	client.On("TaskList", mock.Anything, mock.Anything).
		Return([]swarm.Task{}, errdefs.NotFound(errors.New("service svc-1 not found")))
	// Removing the service again is harmless; the test does not require it.
	client.On("ServiceRemove", mock.Anything, "svc-1").
		Return(errdefs.NotFound(errors.New("service svc-1 not found"))).Maybe()
	client.On("VolumeRemove", mock.Anything, "volume_build_42_x", true).Return(nil).Once()
	builder := newDockerImageBuilder(client, nil)

	err := builder.doDockerImageBuild("volume_build_42_x", "registry/dev/img:42", "42", make(chan *pb.DockerImageResponse, 1))

	assert.NotNil(t, err)
	client.AssertExpectations(t)
}

// The RPC must be answered by the server, not left to the generated "unimplemented" stub, and it
// answers a failed stop in the response, never as a gRPC error. An empty id needs no Docker client.
func TestServerAnswersStopDockerImageBuildInTheResponseNotAsAnError(t *testing.T) {
	s := &server{}

	response, err := s.StopDockerImageBuild(context.Background(), &pb.StopDockerImageBuildRequest{BuildId: ""})

	assert.Nil(t, err)
	assert.False(t, response.GetStopped())
	assert.NotEmpty(t, response.GetError())
}
