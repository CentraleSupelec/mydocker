package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/api/types/mount"
	"github.com/docker/docker/api/types/swarm"
	"github.com/docker/docker/client"
	log "github.com/sirupsen/logrus"

	pb "github.com/centralesupelec/mydocker/docker-api/protobuf"
)

// buildWorkVolumeInitCommand returns the shell command the volume-init service
// runs on the work volume (saveStudentWork), or "" when there is nothing to do.
//
// It holds the run-uid ownership steps of the student volume, byte for byte
// (root chown, capped walk, refusal markers), and nothing else: never the seed,
// which would write into the volume and stop Docker copying the image's
// directory into an empty work volume (FS backends), and no chmod or
// change_owner rows, which belong to the student volume.
func buildWorkVolumeInitCommand(runUid string) string {
	if "" == runUid {
		return ""
	}
	cmd := buildVolumeInitCommand(nil, "", runUid)
	if !c.StudentVolumeSeed {
		return cmd
	}
	// The student command puts the seed step first: drop it, so the ownership
	// steps stay the very ones the student volume gets.
	ids := strings.SplitN(runUid, ":", 2)
	uid, gid := ids[0], ids[0]
	if 2 == len(ids) {
		gid = ids[1]
	}
	return strings.TrimPrefix(cmd, tolerate(buildVolumeSeedCommand(uid, gid), "seed")+" && ")
}

// volumeInitServiceSpec is the shape of every volume-init one-shot: alpine as
// root, the command on one volume mounted at MOUNT_TARGET, no restart.
func volumeInitServiceSpec(serviceName, command string, volume mount.Mount) swarm.ServiceSpec {
	return swarm.ServiceSpec{
		Annotations: swarm.Annotations{
			Name: serviceName,
			// One-shot, like the save and the build: removed once it completes,
			// and reaped by label if this process never gets there. A leaked
			// volume-init also keeps a mount on its volume, which stops the
			// plugin unmapping it.
			Labels: map[string]string{oneShotLabel: "true"},
		},
		TaskTemplate: swarm.TaskSpec{
			ContainerSpec: &swarm.ContainerSpec{
				Image:   "alpine:3.22.2",
				Command: []string{"sh", "-c", command},
				User:    "root",
				Mounts:  []mount.Mount{volume},
			},
			RestartPolicy: &swarm.RestartPolicy{
				Condition: swarm.RestartPolicyConditionNone,
			},
		},
	}
}

// volumeInitServices returns the one-shot services create runs, in this order,
// before it creates the lab service. studentVolume tells whether the lab mounts
// the student volume (useStudentVolume, and canCreateStudentVolume said yes).
func volumeInitServices(request *pb.ContainerRequest, name, runUid string, studentVolume bool) []swarm.ServiceSpec {
	var specs []swarm.ServiceSpec
	options := request.GetOptions()
	if options == nil {
		return specs
	}

	if studentVolume {
		if command := buildVolumeInitCommand(options.GetPaths(), options.GetUid(), runUid); "" != command {
			specs = append(specs, volumeInitServiceSpec(fmt.Sprintf("volume-init-%s", name), command, mount.Mount{
				Type:   mount.TypeVolume,
				Source: createStudentVolumeName(request.UserID),
				Target: MOUNT_TARGET,
				VolumeOptions: &mount.VolumeOptions{
					DriverConfig: &mount.Driver{
						Name: "centralesupelec/mydockervolume",
						Options: map[string]string{
							"size":        fmt.Sprintf("%d", c.StudentVolumeSize),
							"mkfsOptions": "-O ^mmp",
						},
					},
				},
			}))
		}
	}

	if options.SaveStudentWork {
		if command := buildWorkVolumeInitCommand(runUid); "" != command {
			// The lab's own work mount options: with no pre-creation, this first
			// mount creates the volume.
			specs = append(specs, volumeInitServiceSpec(fmt.Sprintf("volume-init-%s-work", name), command, mount.Mount{
				Type:   mount.TypeVolume,
				Source: name,
				Target: MOUNT_TARGET,
				VolumeOptions: &mount.VolumeOptions{
					DriverConfig: &mount.Driver{
						Name: "centralesupelec/mydockervolume",
						Options: map[string]string{
							"size":        fmt.Sprintf("%d", options.WorkdirSize),
							"mkfsOptions": "-O ^mmp",
						},
					},
				},
			}))
		}
	}

	return specs
}

// volumeInitTaskEnded tells whether a one-shot task will not run any more.
func volumeInitTaskEnded(state swarm.TaskState) bool {
	switch state {
	case swarm.TaskStateComplete, swarm.TaskStateFailed, swarm.TaskStateRejected,
		swarm.TaskStateShutdown, swarm.TaskStateOrphaned, swarm.TaskStateRemove:
		return true
	}
	return false
}

// clearStaleVolumeInitService removes a volume-init one-shot left registered
// under name by an earlier start whose removal did not go through (a Docker API
// refusal, or a task list error). The name is fixed per lab and the cron only
// reaps completed one-shots, so without this the next start would hit a name
// conflict. A leftover whose task still runs is left alone and reported: it
// belongs to a start in progress. The whole check is bounded by
// leftoverCheckTimeout: a stalled Docker connection must not hold a start that
// had no leftover to clear.
func clearStaleVolumeInitService(dockerClient *client.Client, name string) error {
	ctx, cancel := context.WithTimeout(context.Background(), leftoverCheckTimeout)
	defer cancel()

	service, _, err := dockerClient.ServiceInspectWithRaw(ctx, name, types.ServiceInspectOptions{})
	if err != nil {
		if client.IsErrNotFound(err) {
			return nil
		}
		return err
	}
	if service.Spec.Name != name || service.Spec.Labels[oneShotLabel] != "true" {
		return fmt.Errorf("service %s exists and is not a volume-init one-shot", name)
	}

	tasks, err := dockerClient.TaskList(ctx, types.TaskListOptions{
		Filters: filters.NewArgs(
			filters.KeyValuePair{Key: "service", Value: service.ID},
		),
	})
	if err != nil {
		return err
	}
	for _, task := range tasks {
		if !volumeInitTaskEnded(task.Status.State) {
			return fmt.Errorf("volume init service %s is still running", name)
		}
	}

	log.Warnf("Removing leftover volume init service %s (%s)", name, service.ID)
	return dockerClient.ServiceRemove(ctx, service.ID)
}

// leftoverCheckTimeout bounds clearStaleVolumeInitService. A variable so the
// tests can shorten it.
var leftoverCheckTimeout = 10 * time.Second

// runVolumeInitService runs one volume-init one-shot to its end: it creates the
// service, polls its task every 100 ms, logs the run, and removes the service
// once its task has ended. A failed or rejected task is an error: the lab must
// not start on a volume it cannot write. The service is removed in that case
// too, and when its task list cannot be read: its name is fixed per lab and the
// cron only reaps completed one-shots, so a leftover would make Swarm refuse
// the next start's one-shot. A leftover from an earlier start whose removal
// failed is cleared before the creation. Clearing is best effort: when it
// fails (a Docker API error, a one-shot still running) the creation still
// runs, so a start with no leftover does not depend on the extra calls, and a
// leftover that stayed fails the start on the name conflict.
func runVolumeInitService(dockerClient *client.Client, serviceSpec swarm.ServiceSpec) error {
	log.Debugln("Full Command :", serviceSpec.TaskTemplate.ContainerSpec.Command[2])

	if err := clearStaleVolumeInitService(dockerClient, serviceSpec.Name); err != nil {
		log.Warnf("Could not clear a leftover volume init service %s: %v", serviceSpec.Name, err)
	}

	started := time.Now()
	resp, err := dockerClient.ServiceCreate(context.TODO(), serviceSpec, types.ServiceCreateOptions{})
	if err != nil {
		return err
	}

	remove := func() {
		if err := dockerClient.ServiceRemove(context.TODO(), resp.ID); err != nil {
			log.Errorf("Failed to remove service %s: %v", resp.ID, err)
		}
	}

	for {
		tasks, err := dockerClient.TaskList(context.TODO(), types.TaskListOptions{
			Filters: filters.NewArgs(
				filters.KeyValuePair{Key: "service", Value: resp.ID},
			),
		})
		if err != nil {
			remove()
			return err
		}

		if len(tasks) == 0 {
			time.Sleep(100 * time.Millisecond)
			continue
		}

		task := tasks[0]
		switch task.Status.State {
		case swarm.TaskStateComplete:
			logVolumeInit(dockerClient, serviceSpec.Name, task, time.Since(started))
			remove()
			return nil
		case swarm.TaskStateFailed, swarm.TaskStateRejected:
			// Logs first: they go with the service.
			logVolumeInit(dockerClient, serviceSpec.Name, task, time.Since(started))
			remove()
			return fmt.Errorf("volume init service failed: %s", task.Status.Err)
		case swarm.TaskStateShutdown, swarm.TaskStateOrphaned:
			// These states are terminal too: the one-shot will not run again.
			logVolumeInit(dockerClient, serviceSpec.Name, task, time.Since(started))
			remove()
			return fmt.Errorf("volume init service stopped in state %s: %s", task.Status.State, task.Status.Err)
		}

		time.Sleep(100 * time.Millisecond)
	}
}
