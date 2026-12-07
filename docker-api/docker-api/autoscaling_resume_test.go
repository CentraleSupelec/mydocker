package main

import (
	"context"
	"strings"
	"testing"
	"time"

	pb "github.com/centralesupelec/mydocker/docker-api/protobuf"
	"github.com/go-co-op/gocron"
	log "github.com/sirupsen/logrus"
	logtest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

// A type whose autoscaling was stopped after failed Swarm joins starts again when an
// administrator creates or saves it. The back says which type that was in the push it sends
// (InitAutoscalingRequest.changedOwner); pushes that carry no such name resume nothing.

// resumeTestServer gives a test the package list, empty and not loaded, an empty failure
// tracker, and long cron intervals, and puts the globals back afterwards.
func resumeTestServer(t *testing.T) *server {
	t.Helper()
	resetAutoscalingState(t)
	scaleUpConfig.JoinFailures = joinFailureTracker{}
	t.Cleanup(func() { scaleUpConfig.JoinFailures = joinFailureTracker{} })
	return &server{cronScheduler: gocron.NewScheduler(time.UTC)}
}

// infoLines records the INFO lines the Go API writes through the standard logger during a test.
func infoLines(t *testing.T) func() []string {
	t.Helper()
	hook := logtest.NewGlobal()
	t.Cleanup(func() { log.StandardLogger().ReplaceHooks(make(log.LevelHooks)) })
	return func() []string {
		lines := []string{}
		for _, entry := range hook.AllEntries() {
			if entry.Level == log.InfoLevel {
				lines = append(lines, entry.Message)
			}
		}
		return lines
	}
}

func stopTypes(t *testing.T, owners ...string) {
	t.Helper()
	for _, owner := range owners {
		for _, node := range []string{"vm-1", "vm-2", "vm-3"} {
			scaleUpConfig.JoinFailures.recordFailure(owner, owner+"-"+node)
		}
		require.True(t, scaleUpConfig.JoinFailures.isPaused(owner), owner)
	}
}

// pushOf is the push of a cluster whose autoscaled types are the given owners, all configured the
// same way, naming changed as the type an administrator just saved ("" when none).
func pushOf(changed string, owners ...string) *pb.InitAutoscalingRequest {
	request := &pb.InitAutoscalingRequest{Owners: map[string]*pb.OwnerAutoscalingConfig{}, ChangedOwner: changed}
	for _, owner := range owners {
		request.Owners[owner] = &pb.OwnerAutoscalingConfig{
			MinIdleNodesCount: 1,
			MaxNodesCount:     3,
			InstancesRegions: []*pb.InstanceRegionsConfig{{
				InstanceType: "b3-8",
				Regions:      []*pb.ScalingRegion{{ImageId: "img-1", Region: "GRA11"}},
			}},
		}
	}
	return request
}

func TestAPushNamingAStoppedTypeResumesItEvenWhenItsConfigurationIsUnchanged(t *testing.T) {
	s := resumeTestServer(t)
	stopTypes(t, "gpu-a", "cpu")
	info := infoLines(t)

	// The list is the same one the Go API already holds: a save with no change.
	response, err := s.InitAutoscaling(context.Background(), pushOf("", "gpu-a", "cpu"))
	require.NoError(t, err)
	require.Empty(t, response.GetError())
	require.True(t, scaleUpConfig.JoinFailures.isPaused("gpu-a"), "a push that names no type resumes nothing")
	require.NotContains(t, info(), "Autoscaling resumed for type gpu-a")

	response, err = s.InitAutoscaling(context.Background(), pushOf("gpu-a", "gpu-a", "cpu"))

	require.NoError(t, err)
	assert.Empty(t, response.GetError())
	assert.False(t, scaleUpConfig.JoinFailures.isPaused("gpu-a"), "the saved type creates VMs again")
	assert.Equal(t, 0, scaleUpConfig.JoinFailures.failureCount("gpu-a"), "its count starts again from zero")
	assert.Contains(t, info(), "Autoscaling resumed for type gpu-a", "the recette reads this line")

	// Resumed does not mean forgiven: three new failed joins stop it again.
	scaleUpConfig.JoinFailures.recordFailure("gpu-a", "gpu-a-vm-4")
	scaleUpConfig.JoinFailures.recordFailure("gpu-a", "gpu-a-vm-5")
	assert.False(t, scaleUpConfig.JoinFailures.isPaused("gpu-a"))
	_, reached := scaleUpConfig.JoinFailures.recordFailure("gpu-a", "gpu-a-vm-6")
	assert.True(t, reached)
}

func TestOnlyTheTypeNamedByThePushIsResumed(t *testing.T) {
	s := resumeTestServer(t)
	stopTypes(t, "gpu-a", "cpu")
	info := infoLines(t)

	// A name that is no stopped type, and no type of the list, changes nothing and is no error.
	response, err := s.InitAutoscaling(context.Background(), pushOf("nobody", "gpu-a", "cpu"))
	require.NoError(t, err)
	assert.Empty(t, response.GetError())
	assert.True(t, scaleUpConfig.JoinFailures.isPaused("gpu-a"))
	assert.True(t, scaleUpConfig.JoinFailures.isPaused("cpu"))

	// A complete list applied with no name, as the pull at startup or any push of the back does.
	applied, err := s.applyAutoscalingOwners(map[string]scaleUpOwner{"gpu-a": {MaxNodesCount: 3}, "cpu": {MaxNodesCount: 3}}, false)
	require.NoError(t, err)
	require.True(t, applied)
	assert.True(t, scaleUpConfig.JoinFailures.isPaused("gpu-a"), "a list alone resumes nothing")
	assert.True(t, scaleUpConfig.JoinFailures.isPaused("cpu"), "a list alone resumes nothing")

	_, err = s.InitAutoscaling(context.Background(), pushOf("cpu", "gpu-a", "cpu"))

	require.NoError(t, err)
	assert.False(t, scaleUpConfig.JoinFailures.isPaused("cpu"))
	assert.True(t, scaleUpConfig.JoinFailures.isPaused("gpu-a"), "the other stopped type stays stopped")
	assert.Equal(t, []string{"Autoscaling resumed for type cpu"}, resumedLines(info()), "one line, for the type that was stopped and named")
}

func resumedLines(lines []string) []string {
	resumed := []string{}
	for _, line := range lines {
		if strings.HasPrefix(line, "Autoscaling resumed") {
			resumed = append(resumed, line)
		}
	}
	return resumed
}

// Guard, green today: the name of the changed type is field 2 of InitAutoscalingRequest, a
// string, and field 1 (the owners) is untouched. The back sends the same field number.
func TestTheChangedOwnerIsFieldTwoOfInitAutoscalingRequestOnTheWire(t *testing.T) {
	data, err := proto.Marshal(&pb.InitAutoscalingRequest{ChangedOwner: "gpu-a"})
	require.NoError(t, err)
	assert.Equal(t, []byte{0x12, 0x05, 'g', 'p', 'u', '-', 'a'}, data)

	var received pb.InitAutoscalingRequest
	require.NoError(t, proto.Unmarshal([]byte{0x12, 0x05, 'g', 'p', 'u', '-', 'a'}, &received))
	assert.Equal(t, "gpu-a", received.GetChangedOwner())
	assert.Empty(t, received.GetOwners())

	empty, err := proto.Marshal(&pb.InitAutoscalingRequest{})
	require.NoError(t, err)
	assert.Empty(t, empty, "a push that names no type adds nothing to the wire")

	owners, err := proto.Marshal(pushOf("", "a"))
	require.NoError(t, err)
	assert.Equal(t, byte(0x0a), owners[0], "the owners stay field 1")
}
