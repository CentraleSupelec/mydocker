package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/mount"
	"github.com/docker/docker/api/types/swarm"
	"github.com/docker/docker/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A volume-init one-shot whose task fails or is rejected (for example a
// transient mount failure) must not stay registered: its name is fixed per lab,
// the cron only reaps completed one-shots, and the next start would be refused
// by Swarm with "name conflicts with an existing object".

// oneShotDaemon answers the calls runVolumeInitService makes: the service
// creation, a task list holding one task in state, no logs, and the removal,
// which it records.
func oneShotDaemon(t *testing.T, state swarm.TaskState) (*client.Client, func() []string) {
	var mu sync.Mutex
	var removed []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/services/create"):
			writeJson(w, http.StatusCreated, types.ServiceCreateResponse{ID: "init-id"})
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/tasks"):
			writeJson(w, http.StatusOK, []swarm.Task{{
				ID:     "task-id",
				Status: swarm.TaskStatus{State: state, Err: "mount failed"},
			}})
		case r.Method == http.MethodDelete && strings.Contains(r.URL.Path, "/services/"):
			mu.Lock()
			removed = append(removed, r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:])
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
		default:
			writeJson(w, http.StatusNotFound, types.ErrorResponse{Message: "unexpected " + r.URL.Path})
		}
	}))
	t.Cleanup(server.Close)
	cli, err := client.NewClientWithOpts(
		client.WithHost("tcp://"+strings.TrimPrefix(server.URL, "http://")),
		client.WithVersion("1.44"),
	)
	require.NoError(t, err)
	return cli, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), removed...)
	}
}

func oneShotSpec() swarm.ServiceSpec {
	return volumeInitServiceSpec("volume-init-42-7-work", "true", mount.Mount{
		Type:   mount.TypeVolume,
		Source: "42-7",
		Target: MOUNT_TARGET,
	})
}

func TestVolumeInitServiceRemovedWhenItsTaskFailsOrIsRejected(t *testing.T) {
	for _, state := range []swarm.TaskState{swarm.TaskStateFailed, swarm.TaskStateRejected} {
		t.Run(string(state), func(t *testing.T) {
			cli, removed := oneShotDaemon(t, state)

			err := runVolumeInitService(cli, oneShotSpec())

			require.Error(t, err)
			assert.Equal(t, "volume init service failed: mount failed", err.Error(), "the start still fails")
			assert.Equal(t, []string{"init-id"}, removed(), "the one-shot does not block the next start")
		})
	}
}

func TestVolumeInitServiceRemovedWhenItCompletes(t *testing.T) {
	cli, removed := oneShotDaemon(t, swarm.TaskStateComplete)

	require.NoError(t, runVolumeInitService(cli, oneShotSpec()))
	assert.Equal(t, []string{"init-id"}, removed())
}

func TestVolumeInitServiceRemovedWhenItsTaskIsShutdownOrOrphaned(t *testing.T) {
	for _, state := range []swarm.TaskState{swarm.TaskStateShutdown, swarm.TaskStateOrphaned} {
		t.Run(string(state), func(t *testing.T) {
			cli, removed := oneShotDaemon(t, state)

			err := runVolumeInitService(cli, oneShotSpec())

			require.Error(t, err)
			assert.Contains(t, err.Error(), string(state))
			assert.Contains(t, err.Error(), "mount failed")
			assert.Equal(t, []string{"init-id"}, removed(), "the terminal one-shot is cleaned up")
		})
	}
}
