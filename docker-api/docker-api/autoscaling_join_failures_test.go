package main

import (
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/docker/docker/api/types/swarm"
	log "github.com/sirupsen/logrus"
	logtest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// --- the tracker: consecutive failed Swarm joins per type, in memory ---

func TestJoinFailureThresholdIsThreeDistinctVMsOfOneType(t *testing.T) {
	tracker := &joinFailureTracker{}
	assert.Equal(t, 3, joinFailureThreshold)
	assert.False(t, tracker.isPaused("gpu-a"), "a fresh tracker, as after a restart, pauses nothing")
	assert.Equal(t, 0, tracker.failureCount("gpu-a"))

	count, reached := tracker.recordFailure("gpu-a", "vm-1")
	assert.Equal(t, 1, count)
	assert.False(t, reached)
	count, reached = tracker.recordFailure("gpu-a", "vm-2")
	assert.Equal(t, 2, count)
	assert.False(t, reached)
	count, reached = tracker.recordFailure("gpu-a", "vm-2")
	assert.Equal(t, 2, count, "the same VM is counted once")
	assert.False(t, reached)
	assert.False(t, tracker.isPaused("gpu-a"))

	count, reached = tracker.recordFailure("cpu", "vm-9")
	assert.Equal(t, 1, count, "types are counted apart")
	assert.False(t, reached)

	count, reached = tracker.recordFailure("gpu-a", "vm-3")
	assert.Equal(t, 3, count)
	assert.True(t, reached, "the third failure reaches the threshold")
	assert.True(t, tracker.isPaused("gpu-a"))
	assert.False(t, tracker.isPaused("cpu"))

	count, reached = tracker.recordFailure("gpu-a", "vm-4")
	assert.Equal(t, 4, count)
	assert.False(t, reached, "the threshold is reached once, not again at each later failure")
	assert.Equal(t, 4, tracker.failureCount("gpu-a"))
}

func TestAJoinOfANewVMResetsTheCountOfItsTypeOnly(t *testing.T) {
	tracker := &joinFailureTracker{}
	tracker.recordFailure("gpu-a", "vm-1")
	tracker.recordFailure("gpu-a", "vm-2")
	tracker.recordFailure("cpu", "vm-9")

	tracker.recordJoin("gpu-a", "joined-1")

	assert.Equal(t, 0, tracker.failureCount("gpu-a"), "a VM that joins resets the count of its type")
	assert.Equal(t, 1, tracker.failureCount("cpu"), "the other types are left alone")

	tracker.recordFailure("gpu-a", "vm-3")
	tracker.recordJoin("gpu-a", "joined-1")

	assert.Equal(t, 1, tracker.failureCount("gpu-a"), "a VM already seen in the Swarm does not reset the count again")

	tracker.recordFailure("gpu-a", "vm-4")
	_, reached := tracker.recordFailure("gpu-a", "vm-5")
	assert.True(t, reached, "the count restarted from the first reset")
}

// --- scale-down: a VM that stays out of the Swarm past the grace period is a failed join ---

type mailSent struct {
	subject string
	body    string
}

type joinFailureHarness struct {
	t       *testing.T
	svc     scaleDownService
	client  *fakeSwarmClient
	config  *ScaleUpConfig
	hook    *logtest.Hook
	mails   []mailSent
	mailErr error
	now     time.Time
	tf      *TerraformConfig
}

// newJoinFailureHarness serves a list with two types, gpu-a and cpu (min idle 1 and 0), and a
// Terraform state with no VM.
func newJoinFailureHarness(t *testing.T) *joinFailureHarness {
	t.Helper()
	oldGrace := c.ScaleDownAbsentGracePeriod
	c.ScaleDownAbsentGracePeriod = "15m"
	t.Cleanup(func() { c.ScaleDownAbsentGracePeriod = oldGrace })
	logger := log.New()
	logger.SetLevel(log.DebugLevel)
	h := &joinFailureHarness{
		t:      t,
		client: &fakeSwarmClient{},
		hook:   logtest.NewLocal(logger),
		now:    time.Date(2026, 10, 20, 9, 0, 0, 0, time.UTC),
		tf:     &TerraformConfig{NamedWorkers: map[string]TerraformNamedWorker{}},
		config: &ScaleUpConfig{
			Loaded: true,
			ScaleUpOwners: map[string]scaleUpOwner{
				"gpu-a": {MinIdleNodesCount: 1, MaxNodesCount: 3},
				"cpu":   {MinIdleNodesCount: 0, MaxNodesCount: 3},
			},
		},
	}
	h.svc = newScaleDownService(h.client, log.NewEntry(logger), &sync.Mutex{}, h.config, &fakeDeployUtils{}, nil)
	h.svc.now = func() time.Time { return h.now }
	h.svc.alert = func(subject string, body string) error {
		h.mails = append(h.mails, mailSent{subject, body})
		return h.mailErr
	}
	return h
}

// failJoin plays one VM that never joins: Terraform holds it, the Swarm does not, the grace
// period passes, scale-down schedules it, and it is destroyed. It returns what scale-down
// scheduled for removal at the end.
func (h *joinFailureHarness) failJoin(owner string, node string) []string {
	h.t.Helper()
	h.tf.NamedWorkers[node] = TerraformNamedWorker{Name: node, Owner: owner}
	_, err := h.svc.findNodesToDelete(h.tf)
	require.NoError(h.t, err)
	h.now = h.now.Add(16 * time.Minute)
	toDelete, err := h.svc.findNodesToDelete(h.tf)
	require.NoError(h.t, err)
	delete(h.tf.NamedWorkers, node)
	return toDelete
}

func (h *joinFailureHarness) errorLines() []string {
	lines := []string{}
	for _, entry := range h.hook.AllEntries() {
		if entry.Level == log.ErrorLevel {
			lines = append(lines, entry.Message)
		}
	}
	return lines
}

func TestScaleDownCountsAVMAbsentPastTheGraceAsAFailedJoinAndStillDestroysIt(t *testing.T) {
	h := newJoinFailureHarness(t)

	toDelete := h.failJoin("gpu-a", "gpu-a-vm-1")

	assert.Equal(t, []string{"gpu-a-vm-1"}, toDelete, "the destroy of an orphan VM is unchanged")
	assert.Equal(t, 1, h.config.JoinFailures.failureCount("gpu-a"))
	assert.Equal(t, 0, h.config.JoinFailures.failureCount("cpu"))
	assert.Empty(t, h.mails)
	assert.Empty(t, h.errorLines())
}

func TestAtTheThresholdAnErrorLineNamesTheTypeAndTheInfraMailIsSentOnce(t *testing.T) {
	h := newJoinFailureHarness(t)

	h.failJoin("gpu-a", "gpu-a-vm-1")
	h.failJoin("gpu-a", "gpu-a-vm-2")
	assert.Empty(t, h.mails, "no alert below the threshold")
	assert.Empty(t, h.errorLines(), "no ERROR line below the threshold")

	toDelete := h.failJoin("gpu-a", "gpu-a-vm-3")

	assert.Equal(t, []string{"gpu-a-vm-3"}, toDelete)
	assert.True(t, h.config.JoinFailures.isPaused("gpu-a"))
	assert.Equal(t, []string{"Autoscaling stopped creating VMs for type gpu-a after 3 consecutive failed Swarm joins"}, h.errorLines())
	require.Len(t, h.mails, 1)
	assert.Equal(t, "[Autoscaling stopped] type gpu-a", h.mails[0].subject)
	for _, want := range []string{"gpu-a", "gpu-a-vm-1", "gpu-a-vm-2", "gpu-a-vm-3"} {
		assert.True(t, strings.Contains(h.mails[0].body, want), "the mail body names %s: %q", want, h.mails[0].body)
	}

	// A VM created before the stop and expiring after it is one more failure, not a new alert.
	h.failJoin("gpu-a", "gpu-a-vm-4")

	assert.Len(t, h.errorLines(), 1)
	assert.Len(t, h.mails, 1)
	assert.False(t, h.config.JoinFailures.isPaused("cpu"))
}

func TestAFailedInfraMailDoesNotHideTheErrorLineNorBreakScaleDown(t *testing.T) {
	h := newJoinFailureHarness(t)
	h.mailErr = assert.AnError

	h.failJoin("gpu-a", "gpu-a-vm-1")
	h.failJoin("gpu-a", "gpu-a-vm-2")
	toDelete := h.failJoin("gpu-a", "gpu-a-vm-3")

	assert.Equal(t, []string{"gpu-a-vm-3"}, toDelete)
	assert.True(t, h.config.JoinFailures.isPaused("gpu-a"), "the stop does not depend on the mail")
	assert.Len(t, h.mails, 1, "the mail was tried once")
	lines := h.errorLines()
	require.Len(t, lines, 1)
	assert.Contains(t, lines[0], "gpu-a")
}

func TestAVMThatJoinsTheSwarmRestartsTheCountOfItsType(t *testing.T) {
	h := newJoinFailureHarness(t)
	h.failJoin("gpu-a", "gpu-a-vm-1")
	h.failJoin("gpu-a", "gpu-a-vm-2")

	// A VM of the same type joins the Swarm; it stays there from now on.
	h.tf.NamedWorkers["gpu-a-ok"] = TerraformNamedWorker{Name: "gpu-a-ok", Owner: "gpu-a"}
	h.client.nodes = []swarm.Node{readySwarmNode("gpu-a-ok", "gpu-a")}
	_, err := h.svc.findNodesToDelete(h.tf)
	require.NoError(t, err)
	assert.Equal(t, 0, h.config.JoinFailures.failureCount("gpu-a"), "a join resets the count")

	// Two more failures with the joined VM still there are below the threshold again, and the
	// third one reaches it: the count is consecutive failures, not failures while no VM is up.
	h.failJoin("gpu-a", "gpu-a-vm-3")
	h.failJoin("gpu-a", "gpu-a-vm-4")
	assert.False(t, h.config.JoinFailures.isPaused("gpu-a"))
	assert.Empty(t, h.mails)
	assert.Empty(t, h.errorLines())

	h.failJoin("gpu-a", "gpu-a-vm-5")

	assert.True(t, h.config.JoinFailures.isPaused("gpu-a"))
	assert.Len(t, h.mails, 1)
	assert.Len(t, h.errorLines(), 1)
}

func TestTheScaleDownServiceIsBornWithTheInfraMailAsItsAlert(t *testing.T) {
	svc := newScaleDownService(&fakeSwarmClient{}, log.NewEntry(log.New()), &sync.Mutex{}, &ScaleUpConfig{}, &fakeDeployUtils{}, nil)

	assert.NotNil(t, svc.alert, "the existing infra mail (sendEmail) is the default alert")
}

// Guard, green today: a type that is not in the list (deleted, or at max 0) is not autoscaled any
// more; its VMs that never joined are destroyed as before and raise no alert.
func TestTheFailedJoinsOfATypeThatIsNotInTheListRaiseNoAlert(t *testing.T) {
	h := newJoinFailureHarness(t)

	for _, node := range []string{"gone-vm-1", "gone-vm-2", "gone-vm-3", "gone-vm-4"} {
		assert.Equal(t, []string{node}, h.failJoin("gone", node))
	}

	assert.False(t, h.config.JoinFailures.isPaused("gone"))
	assert.Empty(t, h.mails)
	assert.Empty(t, h.errorLines())
}

// --- scale-up: no VM for a type that is stopped, the others are untouched ---

type capturingDeployUtils struct {
	DeployUtilsInterface
	configs []*TerraformConfig
}

func (d *capturingDeployUtils) launchTerraform(config *TerraformConfig, _ deployCallback, _ bool) error {
	d.configs = append(d.configs, config)
	return nil
}

type emptyInfraUtils struct{}

func (emptyInfraUtils) buildConfigFromExistingInfra() (*TerraformConfig, error) {
	return &TerraformConfig{NamedWorkers: map[string]TerraformNamedWorker{}}, nil
}

func newJoinFailureScaleUp(config *ScaleUpConfig, deploy *capturingDeployUtils) scaleUpService {
	return newScaleUpService(nil, log.NewEntry(log.New()), &sync.Mutex{}, config, deploy, emptyInfraUtils{})
}

func twoTypesWithAMinIdleOfOne() *ScaleUpConfig {
	owner := scaleUpOwner{
		MinIdleNodesCount: 1,
		MaxNodesCount:     3,
		InstancesRegions:  []InstanceRegions{{InstanceType: "b3-8", Regions: []ScalingRegion{{ImageId: "img-1", Region: "GRA11"}}}},
	}
	return &ScaleUpConfig{Loaded: true, ScaleUpOwners: map[string]scaleUpOwner{"gpu-a": owner, "cpu": owner}}
}

func ownersOfNewWorkers(configs []*TerraformConfig) []string {
	owners := []string{}
	for _, config := range configs {
		for _, worker := range config.NamedWorkers {
			owners = append(owners, worker.Owner)
		}
	}
	return owners
}

func TestScaleUpCreatesNoVMForAStoppedTypeAndStillCreatesForTheOthers(t *testing.T) {
	config := twoTypesWithAMinIdleOfOne()
	for _, node := range []string{"vm-1", "vm-2", "vm-3"} {
		config.JoinFailures.recordFailure("gpu-a", node)
	}
	deploy := &capturingDeployUtils{}
	svc := newJoinFailureScaleUp(config, deploy)

	err := svc.createNodes(map[string]int64{}, map[string]int64{})

	require.NoError(t, err)
	assert.Equal(t, []string{"cpu"}, ownersOfNewWorkers(deploy.configs), "gpu-a is stopped, cpu gets its VM")

	// Every type stopped: nothing to create, so no Terraform run at all.
	for _, node := range []string{"vm-4", "vm-5", "vm-6"} {
		config.JoinFailures.recordFailure("cpu", node)
	}
	deploy.configs = nil

	err = svc.createNodes(map[string]int64{}, map[string]int64{})

	require.NoError(t, err)
	assert.Empty(t, deploy.configs)
}

// Guard, green today: below the threshold a type keeps getting its VMs.
func TestScaleUpStillCreatesForATypeBelowTheThreshold(t *testing.T) {
	config := twoTypesWithAMinIdleOfOne()
	config.JoinFailures.recordFailure("gpu-a", "vm-1")
	config.JoinFailures.recordFailure("gpu-a", "vm-2")
	deploy := &capturingDeployUtils{}
	svc := newJoinFailureScaleUp(config, deploy)

	err := svc.createNodes(map[string]int64{}, map[string]int64{})

	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"gpu-a", "cpu"}, ownersOfNewWorkers(deploy.configs))
}
