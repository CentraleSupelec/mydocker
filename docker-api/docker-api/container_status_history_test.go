package main

import (
	"fmt"
	"sync"
	"testing"

	pb "github.com/centralesupelec/mydocker/docker-api/protobuf"
	tasksTypes "github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/swarm"
	log "github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

// The status of a student service is decided by its current task (the one whose desired state
// is running, else ready, else shutdown). Failed tasks left in the Swarm history by an earlier
// crash or a worker reboot do not make a service whose current task runs without error
// "unstable"; they still count while no task runs.

// historyOldFailedTask is a task Swarm keeps in the service history after it failed.
func historyOldFailedTask(err string) swarm.Task {
	return swarm.Task{
		DesiredState: swarm.TaskStateShutdown,
		Status:       swarm.TaskStatus{State: swarm.TaskStateFailed, Err: err},
	}
}

// historyCurrentTask is the task Swarm wants running now, in the given state.
func historyCurrentTask(state swarm.TaskState, err string) swarm.Task {
	return swarm.Task{
		DesiredState: swarm.TaskStateRunning,
		Status:       swarm.TaskStatus{State: state, Err: err},
	}
}

// historyStatuses runs one status round over the given services, each with its own task list,
// and returns the answers sent, by service name ("<userId>-<courseId>").
func historyStatuses(t *testing.T, tasksByService map[string][]swarm.Task) map[string]*pb.ContainerStatusResponse {
	t.Helper()
	client := new(containerStatusSendTestClient)
	watched := map[string]bool{}
	for service, tasks := range tasksByService {
		name := service
		watched[name] = true
		client.On("TaskList", mock.Anything, mock.MatchedBy(func(options tasksTypes.TaskListOptions) bool {
			return options.Filters.Get("service")[0] == name
		})).Return(tasks, nil)
	}
	out := make(chan *pb.ContainerStatusResponse, len(tasksByService))
	service := newContainerStatusService(client, log.NewEntry(log.New()), watched, &sync.RWMutex{}, &out)

	service.sendContainerStatus()

	require.Len(t, out, len(tasksByService), "one status answer per watched service")
	answers := map[string]*pb.ContainerStatusResponse{}
	for range tasksByService {
		response := <-out
		answers[response.UserID+"-"+response.CourseID] = response
	}
	return answers
}

func historyStatus(t *testing.T, service string, tasks []swarm.Task) *pb.ContainerStatusResponse {
	t.Helper()
	answers := historyStatuses(t, map[string][]swarm.Task{service: tasks})
	require.Contains(t, answers, service)
	return answers[service]
}

// The reproduction on the card (2026-11-04): after a host reboot, services 1-1 and 2-1 run again
// (1/1), each with the one task the shutdown killed left in its history.
func TestStatusRunningServicesAfterAWorkerRebootAreRunning(t *testing.T) {
	answers := historyStatuses(t, map[string][]swarm.Task{
		"1-1": {
			historyOldFailedTask("No such container: 0c3f6a1e9b2d"),
			historyCurrentTask(swarm.TaskStateRunning, ""),
		},
		"2-1": {
			historyCurrentTask(swarm.TaskStateRunning, ""),
			historyOldFailedTask("task: non-zero exit (255)"),
		},
	})

	for _, service := range []string{"1-1", "2-1"} {
		require.Contains(t, answers, service)
		assert.Equal(t, pb.ContainerStatusResponse_RUNNING, answers[service].State, service)
		assert.Equal(t, "", answers[service].ErrorMessage, service)
		assert.Equal(t, "1", answers[service].CourseID, service)
		assert.False(t, answers[service].IsAdmin, service)
	}
}

// However many failed tasks sit in the history, a current task that runs with no error is
// reported running. This includes a service that crashes in a loop, for the seconds its task
// runs between two crashes (the card left that edge open; decided in the plan).
func TestStatusRunningTaskIsRunningWhateverTheNumberOfPastFailures(t *testing.T) {
	for _, failures := range []int{1, 3, 10} {
		t.Run(fmt.Sprintf("%d past failures", failures), func(t *testing.T) {
			tasks := []swarm.Task{}
			for i := 0; i < failures; i++ {
				tasks = append(tasks, historyOldFailedTask("task: non-zero exit (1)"))
			}
			tasks = append(tasks, historyCurrentTask(swarm.TaskStateRunning, ""))

			response := historyStatus(t, "7-42", tasks)

			assert.Equal(t, pb.ContainerStatusResponse_RUNNING, response.State)
			assert.Equal(t, "", response.ErrorMessage)
			assert.Equal(t, "7", response.UserID)
			assert.Equal(t, "42", response.CourseID)
		})
	}
}

// Swarm returns the tasks in no set order: where the running task sits makes no difference.
func TestStatusRunningTaskIsRunningWhereverItSitsInTheTaskList(t *testing.T) {
	running := historyCurrentTask(swarm.TaskStateRunning, "")
	old := historyOldFailedTask("No such container: 9d81c2")
	orders := map[string][]swarm.Task{
		"running first":   {running, old, old},
		"running between": {old, running, old},
	}
	for name, tasks := range orders {
		t.Run(name, func(t *testing.T) {
			response := historyStatus(t, "3-5", tasks)

			assert.Equal(t, pb.ContainerStatusResponse_RUNNING, response.State)
			assert.Equal(t, "", response.ErrorMessage)
		})
	}
}

// Guard, green today: while the current task is not running yet (a crash loop between two
// crashes, or a restart in progress), the failed tasks still count, with this exact message.
func TestStatusCurrentTaskNotRunningWithPastFailuresIsUnstable(t *testing.T) {
	cases := map[string]struct {
		state swarm.TaskState
		want  pb.ContainerStatusResponse_State
	}{
		"preparing": {swarm.TaskStatePreparing, pb.ContainerStatusResponse_PREPARING},
		"starting":  {swarm.TaskStateStarting, pb.ContainerStatusResponse_STARTING},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			response := historyStatus(t, "4-8", []swarm.Task{
				historyOldFailedTask("task: non-zero exit (1)"),
				historyCurrentTask(tc.state, ""),
				historyOldFailedTask("task: non-zero exit (1)"),
			})

			assert.Equal(t, tc.want, response.State)
			assert.Equal(t, "service has 2 failed tasks and is unstable", response.ErrorMessage)
		})
	}
}

// Guard, green today: the own error of the current task is reported as it is, not the count.
func TestStatusErrorOfTheCurrentTaskIsReportedAsIs(t *testing.T) {
	response := historyStatus(t, "4-9", []swarm.Task{
		historyOldFailedTask("task: non-zero exit (1)"),
		historyCurrentTask(swarm.TaskStateFailed, "task: non-zero exit (2)"),
	})

	assert.Equal(t, pb.ContainerStatusResponse_FAILED, response.State)
	assert.Equal(t, "task: non-zero exit (2)", response.ErrorMessage)
}

// Guard, green today: a service whose only task runs, with no history, is running.
func TestStatusRunningTaskWithNoHistoryIsRunning(t *testing.T) {
	response := historyStatus(t, "4-10", []swarm.Task{historyCurrentTask(swarm.TaskStateRunning, "")})

	assert.Equal(t, pb.ContainerStatusResponse_RUNNING, response.State)
	assert.Equal(t, "", response.ErrorMessage)
}
