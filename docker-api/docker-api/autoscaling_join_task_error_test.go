package main

import (
	"context"
	"testing"

	tasksTypes "github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/swarm"
	"github.com/stretchr/testify/assert"
)

// taskErrorSwarmClient serves a node list but fails every task lookup.
type taskErrorSwarmClient struct {
	*fakeSwarmClient
}

func (f taskErrorSwarmClient) TaskList(context.Context, tasksTypes.TaskListOptions) ([]swarm.Task, error) {
	return nil, assert.AnError
}

func TestAJoinedVMWhoseTaskLookupFailsStillRestartsTheCountOfItsType(t *testing.T) {
	h := newJoinFailureHarness(t)
	h.svc.dockerClient = taskErrorSwarmClient{h.client}
	h.config.JoinFailures.recordFailure("gpu-a", "gpu-a-vm-1")
	h.config.JoinFailures.recordFailure("gpu-a", "gpu-a-vm-2")

	// A VM of the type has joined the Swarm, but its tasks cannot be listed.
	h.tf.NamedWorkers["gpu-a-ok"] = TerraformNamedWorker{Name: "gpu-a-ok", Owner: "gpu-a"}
	h.client.nodes = []swarm.Node{readySwarmNode("gpu-a-ok", "gpu-a")}

	toDelete := h.failJoin("gpu-a", "gpu-a-vm-3")

	assert.Equal(t, []string{"gpu-a-vm-3"}, toDelete, "the destroy of an orphan VM is unchanged")
	assert.Equal(t, 1, h.config.JoinFailures.failureCount("gpu-a"), "the join reset the count before the third failure")
	assert.False(t, h.config.JoinFailures.isPaused("gpu-a"))
	assert.Empty(t, h.mails)
}
