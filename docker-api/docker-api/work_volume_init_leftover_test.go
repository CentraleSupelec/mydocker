package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/swarm"
	"github.com/docker/docker/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A volume-init one-shot that stays registered after its start failed (the
// removal refused by the Docker API, or the task list unreadable) must not
// block the next start of the same lab: its name is fixed per lab and the cron
// only reaps completed one-shots.

type leftoverService struct {
	id    string
	name  string
	state swarm.TaskState
}

// leftoverDaemon is a stateful fake Swarm manager: services by name, a name
// conflict on creation, one task per service in the state given at creation
// (states, in creation order), and removals that fail while refuseRemove is set.
type leftoverDaemon struct {
	mu           sync.Mutex
	services     []*leftoverService
	states       []swarm.TaskState
	created      int
	removed      []string
	refuseRemove bool
	failTasks    bool
	failInspect  bool
	stallInspect time.Duration
}

func (d *leftoverDaemon) find(key string) *leftoverService {
	for _, s := range d.services {
		if s.id == key || s.name == key {
			return s
		}
	}
	return nil
}

func (d *leftoverDaemon) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	d.mu.Lock()
	stall := d.stallInspect
	d.mu.Unlock()
	if stall > 0 && r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/services/") && !strings.HasSuffix(r.URL.Path, "/logs") {
		// A stalled lookup, outside the lock so the other calls go on
		time.Sleep(stall)
	}

	d.mu.Lock()
	defer d.mu.Unlock()
	key := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
	switch {
	case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/services/create"):
		var spec swarm.ServiceSpec
		if err := json.NewDecoder(r.Body).Decode(&spec); err != nil {
			writeJson(w, http.StatusBadRequest, types.ErrorResponse{Message: err.Error()})
			return
		}
		if d.find(spec.Name) != nil {
			writeJson(w, http.StatusConflict, types.ErrorResponse{Message: "name conflicts with an existing object"})
			return
		}
		state := d.states[d.created]
		d.created++
		s := &leftoverService{id: fmt.Sprintf("svc-%d", d.created), name: spec.Name, state: state}
		d.services = append(d.services, s)
		writeJson(w, http.StatusCreated, types.ServiceCreateResponse{ID: s.id})
	case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/tasks"):
		if d.failTasks {
			writeJson(w, http.StatusInternalServerError, types.ErrorResponse{Message: "task list unavailable"})
			return
		}
		var tasks []swarm.Task
		for _, s := range d.services {
			if strings.Contains(r.URL.Query().Get("filters"), `"`+s.id+`"`) {
				tasks = append(tasks, swarm.Task{ID: "task-" + s.id, ServiceID: s.id, Status: swarm.TaskStatus{State: s.state, Err: "mount failed"}})
			}
		}
		writeJson(w, http.StatusOK, tasks)
	case r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/services/"):
		if d.failInspect {
			writeJson(w, http.StatusInternalServerError, types.ErrorResponse{Message: "inspect unavailable"})
			return
		}
		s := d.find(key)
		if s == nil {
			writeJson(w, http.StatusNotFound, types.ErrorResponse{Message: "service " + key + " not found"})
			return
		}
		writeJson(w, http.StatusOK, swarm.Service{ID: s.id, Spec: swarm.ServiceSpec{Annotations: swarm.Annotations{
			Name:   s.name,
			Labels: map[string]string{oneShotLabel: "true"},
		}}})
	case r.Method == http.MethodDelete && strings.Contains(r.URL.Path, "/services/"):
		if d.refuseRemove {
			writeJson(w, http.StatusInternalServerError, types.ErrorResponse{Message: "removal refused"})
			return
		}
		for i, s := range d.services {
			if s.id == key {
				d.services = append(d.services[:i], d.services[i+1:]...)
				d.removed = append(d.removed, key)
				w.WriteHeader(http.StatusOK)
				return
			}
		}
		writeJson(w, http.StatusNotFound, types.ErrorResponse{Message: "service " + key + " not found"})
	case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/logs"):
		w.WriteHeader(http.StatusOK)
	default:
		writeJson(w, http.StatusNotFound, types.ErrorResponse{Message: "unexpected " + r.URL.Path})
	}
}

func (d *leftoverDaemon) set(f func(d *leftoverDaemon)) {
	d.mu.Lock()
	defer d.mu.Unlock()
	f(d)
}

func (d *leftoverDaemon) registered() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	var names []string
	for _, s := range d.services {
		names = append(names, s.id)
	}
	return names
}

func (d *leftoverDaemon) removals() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.removed...)
}

func newLeftoverDaemon(t *testing.T, states ...swarm.TaskState) (*client.Client, *leftoverDaemon) {
	d := &leftoverDaemon{states: states}
	server := httptest.NewServer(d)
	t.Cleanup(server.Close)
	cli, err := client.NewClientWithOpts(
		client.WithHost("tcp://"+strings.TrimPrefix(server.URL, "http://")),
		client.WithVersion("1.44"),
	)
	require.NoError(t, err)
	return cli, d
}

// The review's case: the first start fails and its removal is refused, so the
// failed one-shot stays; once the Docker API recovers, the next start clears it
// and runs.
func TestVolumeInitServiceNextStartClearsALeftoverWhoseRemovalWasRefused(t *testing.T) {
	cli, d := newLeftoverDaemon(t, swarm.TaskStateFailed, swarm.TaskStateComplete)
	d.set(func(d *leftoverDaemon) { d.refuseRemove = true })

	err := runVolumeInitService(cli, oneShotSpec())
	require.Error(t, err)
	assert.Equal(t, "volume init service failed: mount failed", err.Error())
	require.Equal(t, []string{"svc-1"}, d.registered(), "the refused removal leaves the one-shot")

	d.set(func(d *leftoverDaemon) { d.refuseRemove = false })
	require.NoError(t, runVolumeInitService(cli, oneShotSpec()), "the next start is not blocked")
	assert.Equal(t, []string{"svc-1", "svc-2"}, d.removals(), "the leftover, then the new one-shot")
	assert.Empty(t, d.registered())
}

// A task list that cannot be read after the creation: the start fails, and the
// one-shot is removed so that it does not block the next start.
func TestVolumeInitServiceRemovedWhenItsTaskListFails(t *testing.T) {
	cli, d := newLeftoverDaemon(t, swarm.TaskStateFailed)
	d.set(func(d *leftoverDaemon) { d.failTasks = true })

	require.Error(t, runVolumeInitService(cli, oneShotSpec()))
	assert.Equal(t, []string{"svc-1"}, d.removals())
	assert.Empty(t, d.registered())
}

// The leftover check is best effort: a lookup the Docker API answers with an
// error other than not found does not stop the start, which goes on as it did
// before the check existed (any course, with or without a run uid).
func TestVolumeInitServiceRunsWhenTheLeftoverLookupFails(t *testing.T) {
	cli, d := newLeftoverDaemon(t, swarm.TaskStateComplete)
	d.set(func(d *leftoverDaemon) { d.failInspect = true })

	require.NoError(t, runVolumeInitService(cli, oneShotSpec()))
	assert.Equal(t, []string{"svc-1"}, d.removals())
	assert.Empty(t, d.registered())
}

// A lookup that never answers is cut at leftoverCheckTimeout, and the start
// goes on.
func TestVolumeInitServiceRunsWhenTheLeftoverLookupStalls(t *testing.T) {
	previous := leftoverCheckTimeout
	leftoverCheckTimeout = 50 * time.Millisecond
	t.Cleanup(func() { leftoverCheckTimeout = previous })
	cli, d := newLeftoverDaemon(t, swarm.TaskStateComplete)
	d.set(func(d *leftoverDaemon) { d.stallInspect = time.Second })

	started := time.Now()
	require.NoError(t, runVolumeInitService(cli, oneShotSpec()))
	assert.Less(t, time.Since(started), time.Second, "the start did not wait for the stalled lookup")
	assert.Equal(t, []string{"svc-1"}, d.removals())
}

// Guard: a one-shot of the same name whose task still runs belongs to a start
// in progress; it is not removed, and this start fails.
func TestVolumeInitServiceLeavesARunningOneShotAlone(t *testing.T) {
	cli, d := newLeftoverDaemon(t, swarm.TaskStateRunning, swarm.TaskStateComplete)
	d.set(func(d *leftoverDaemon) {
		d.services = append(d.services, &leftoverService{id: "svc-0", name: "volume-init-42-7-work", state: swarm.TaskStateRunning})
	})

	require.Error(t, runVolumeInitService(cli, oneShotSpec()))
	assert.Empty(t, d.removals())
	assert.Equal(t, []string{"svc-0"}, d.registered())
}
