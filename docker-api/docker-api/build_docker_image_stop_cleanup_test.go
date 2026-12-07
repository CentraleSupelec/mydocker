package main

import (
	"errors"
	"testing"

	pb "github.com/centralesupelec/mydocker/docker-api/protobuf"
	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/swarm"
	"github.com/docker/docker/errdefs"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
)

// Right after a stop removes the service, its container may still be shutting down and holding the
// build volume busy, so the first removal can fail. Nothing else reclaims that volume once the
// worker returns: the removal must be retried, not abandoned after one failure.
func TestDoDockerImageBuildRetriesTheVolumeRemovalWhenTheServiceIsGone(t *testing.T) {
	defer shortCleanupBudget()()
	client := newStopBuildDockerClient(t)
	client.On("Info", mock.Anything).Return(types.Info{}, errors.New("no swarm info"))
	client.On("ServiceCreate", mock.Anything, mock.Anything, mock.Anything).
		Return(types.ServiceCreateResponse{ID: "svc-1"}, nil).Once()
	client.On("TaskList", mock.Anything, mock.Anything).
		Return([]swarm.Task{}, errdefs.NotFound(errors.New("service svc-1 not found")))
	client.On("ServiceRemove", mock.Anything, "svc-1").
		Return(errdefs.NotFound(errors.New("service svc-1 not found"))).Maybe()
	client.On("VolumeRemove", mock.Anything, "volume_build_42_x", true).
		Return(errors.New("volume is in use")).Once()
	client.On("VolumeRemove", mock.Anything, "volume_build_42_x", true).Return(nil).Once()
	builder := newDockerImageBuilder(client, nil)

	err := builder.doDockerImageBuild("volume_build_42_x", "registry/dev/img:42", "42", make(chan *pb.DockerImageResponse, 1))

	assert.NotNil(t, err)
	client.AssertExpectations(t)
}
