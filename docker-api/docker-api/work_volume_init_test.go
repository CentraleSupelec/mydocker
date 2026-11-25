package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/docker/docker/api/types/mount"
	"github.com/docker/docker/api/types/swarm"

	pb "github.com/centralesupelec/mydocker/docker-api/protobuf"
)

// A course with a run uid and saveStudentWork never started on CS (2026-11-25,
// course 17): the lab runs as the run uid, but the root of its work volume, an
// RBD ext4 filesystem holding lost+found, stays root:root, so the image's start
// script cannot write into workdirPath. Before the lab starts, the work volume
// gets the ownership steps of the student volume (root chown and capped walk,
// with their refusal markers), in a one-shot of its own, and never the seed:
// an empty work volume must stay empty so that Docker still copies the image's
// directory into it (FS backend). Nothing changes without a run uid.

// withVolumeInitConfig sets the config values the volume-init services read
// for one test and returns the restore.
func withVolumeInitConfig() func() {
	size, walk, seed := c.StudentVolumeSize, c.VolumeInitWalkSeconds, c.StudentVolumeSeed
	c.StudentVolumeSize, c.VolumeInitWalkSeconds, c.StudentVolumeSeed = 10, 0, true
	return func() { c.StudentVolumeSize, c.VolumeInitWalkSeconds, c.StudentVolumeSeed = size, walk, seed }
}

// workInitRequest is user 42 on course 7: the lab and its work volume are "42-7".
func workInitRequest(saveStudentWork, useStudentVolume bool, paths []*pb.Path) *pb.ContainerRequest {
	return &pb.ContainerRequest{
		UserID:   "42",
		CourseID: "7",
		Options: &pb.ContainerRequestOptions{
			SaveStudentWork:   saveStudentWork,
			WorkdirSize:       5,
			WorkdirPath:       "/home/jovyan",
			UseStudentVolume:  useStudentVolume,
			StudentVolumePath: "/home/jovyan/student",
			StorageBackend:    pb.StorageBackend_RBD,
			Paths:             paths,
			Uid:               "57439",
		},
	}
}

// studentVolumeInitSpecAsToday is the student volume one-shot exactly as create
// built it inline before this card (container.go, release 2.22.0).
func studentVolumeInitSpecAsToday(request *pb.ContainerRequest, name, runUid string) swarm.ServiceSpec {
	return swarm.ServiceSpec{
		Annotations: swarm.Annotations{
			Name:   fmt.Sprintf("volume-init-%s", name),
			Labels: map[string]string{oneShotLabel: "true"},
		},
		TaskTemplate: swarm.TaskSpec{
			ContainerSpec: &swarm.ContainerSpec{
				Image:   "alpine:3.22.2",
				Command: []string{"sh", "-c", buildVolumeInitCommand(request.Options.GetPaths(), request.Options.GetUid(), runUid)},
				User:    "root",
				Mounts: []mount.Mount{{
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
				}},
			},
			RestartPolicy: &swarm.RestartPolicy{Condition: swarm.RestartPolicyConditionNone},
		},
	}
}

// workVolumeInitSpec is the work volume one-shot: the same service shape as the
// student one, named volume-init-<lab>-work, mounting the work volume (source
// the lab name) at MOUNT_TARGET with the driver options of the lab's own work
// mount, since the first mount may create the volume.
func workVolumeInitSpec(request *pb.ContainerRequest, name, runUid string) swarm.ServiceSpec {
	return swarm.ServiceSpec{
		Annotations: swarm.Annotations{
			Name:   fmt.Sprintf("volume-init-%s-work", name),
			Labels: map[string]string{oneShotLabel: "true"},
		},
		TaskTemplate: swarm.TaskSpec{
			ContainerSpec: &swarm.ContainerSpec{
				Image:   "alpine:3.22.2",
				Command: []string{"sh", "-c", buildWorkVolumeInitCommand(runUid)},
				User:    "root",
				Mounts: []mount.Mount{{
					Type:   mount.TypeVolume,
					Source: name,
					Target: MOUNT_TARGET,
					VolumeOptions: &mount.VolumeOptions{
						DriverConfig: &mount.Driver{
							Name: "centralesupelec/mydockervolume",
							Options: map[string]string{
								"size":        fmt.Sprintf("%d", request.Options.WorkdirSize),
								"mkfsOptions": "-O ^mmp",
							},
						},
					},
				}},
			},
			RestartPolicy: &swarm.RestartPolicy{Condition: swarm.RestartPolicyConditionNone},
		},
	}
}

// The card's case: run uid, saved work, no student volume.
func (suite *ContainerTestSuite) TestVolumeInitServicesWorkVolumeOnly() {
	defer withVolumeInitConfig()()
	request := workInitRequest(true, false, nil)

	specs := volumeInitServices(request, "42-7", "1000:100", false)

	suite.Equal([]swarm.ServiceSpec{workVolumeInitSpec(request, "42-7", "1000:100")}, specs)
	suite.Require().Len(specs, 1)
	suite.Contains(specs[0].TaskTemplate.ContainerSpec.Command[2], "find /student_volume -maxdepth 1 ", "the root chown runs")
}

// Guard of today's behaviour: student volume only, the one-shot is unchanged.
func (suite *ContainerTestSuite) TestVolumeInitServicesStudentVolumeOnlyAsToday() {
	defer withVolumeInitConfig()()
	paths := []*pb.Path{{Value: "*/.cache", Recursive: true, Permissions: 777, ChangeOwner: true}}
	request := workInitRequest(false, true, paths)

	specs := volumeInitServices(request, "42-7", "1000:100", true)

	suite.Equal([]swarm.ServiceSpec{studentVolumeInitSpecAsToday(request, "42-7", "1000:100")}, specs)
}

// Both volumes: the student one-shot first, as today, then the work one; each
// mounts its own volume only.
func (suite *ContainerTestSuite) TestVolumeInitServicesBothVolumes() {
	defer withVolumeInitConfig()()
	request := workInitRequest(true, true, nil)

	specs := volumeInitServices(request, "42-7", "1000:100", true)

	suite.Equal([]swarm.ServiceSpec{
		studentVolumeInitSpecAsToday(request, "42-7", "1000:100"),
		workVolumeInitSpec(request, "42-7", "1000:100"),
	}, specs)
}

// Guard, green today: a run uid with neither volume mounts nothing to prepare.
func (suite *ContainerTestSuite) TestVolumeInitServicesNeitherVolume() {
	defer withVolumeInitConfig()()

	suite.Empty(volumeInitServices(workInitRequest(false, false, nil), "42-7", "1000:100", false))
	suite.Empty(volumeInitServices(&pb.ContainerRequest{UserID: "42", CourseID: "7"}, "42-7", "1000:100", false), "no options")
}

// No run uid: no ownership step on any volume, no work one-shot; the student
// one-shot runs only for its chmod and change_owner rows, as today.
func (suite *ContainerTestSuite) TestVolumeInitServicesWithoutRunUid() {
	defer withVolumeInitConfig()()
	paths := []*pb.Path{{Value: "*/.cache", Recursive: true, Permissions: 777, ChangeOwner: true}}

	suite.Empty(volumeInitServices(workInitRequest(true, true, nil), "42-7", "", true), "no rows")
	suite.Empty(volumeInitServices(workInitRequest(true, false, nil), "42-7", "", false), "work volume only")

	request := workInitRequest(true, true, paths)
	suite.Equal(
		[]swarm.ServiceSpec{studentVolumeInitSpecAsToday(request, "42-7", "")},
		volumeInitServices(request, "42-7", "", true),
		"rows: the student one-shot as today, no work one-shot",
	)
}

// The work volume gets the ownership steps of the student volume, byte for
// byte (same walk, cap and refusal markers), and never the seed.
func (suite *ContainerTestSuite) TestWorkVolumeInitCommandIsTheOwnershipStepsWithoutSeed() {
	defer withVolumeInitConfig()()

	cmd := buildWorkVolumeInitCommand("1000:100")

	suite.NotContains(cmd, "ls -A", "no seed, even with StudentVolumeSeed on")
	c.StudentVolumeSeed = false
	suite.Equal(buildVolumeInitCommand(nil, "", "1000:100"), cmd)
	suite.NotEmpty(cmd)

	c.VolumeInitWalkSeconds = 30
	suite.Contains(buildWorkVolumeInitCommand("1000:100"), "timeout 30 find /student_volume ", "cap from the config")
	suite.Contains(buildWorkVolumeInitCommand("1000"), "chown -h 1000:1000 ", "gid defaults to the uid")
}

// Guard, green today: without a run uid there is nothing to run.
func (suite *ContainerTestSuite) TestWorkVolumeInitCommandEmptyWithoutRunUid() {
	defer withVolumeInitConfig()()

	suite.Equal("", buildWorkVolumeInitCommand(""))
}

// A work volume left by an earlier session: the command runs on it, reports a
// clean walk and leaves its content as it is (lost+found kept, nothing seeded).
func (suite *ContainerTestSuite) TestWorkVolumeInitOnANonEmptyVolumeKeepsItsContent() {
	defer withVolumeInitConfig()()
	dir := suite.T().TempDir()
	suite.Require().NoError(os.MkdirAll(filepath.Join(dir, "lost+found"), 0o700))
	suite.Require().NoError(os.WriteFile(filepath.Join(dir, "notebook.ipynb"), []byte("{}"), 0o644))

	out, err := runVolumeInit(suite, buildWorkVolumeInitCommand(selfRunUid()), dir)

	suite.NoError(err, out)
	walk, capHit := volumeInitWalkResult(out)
	suite.Equal("0, xargs exit 0", walk, out)
	suite.False(capHit)
	suite.Empty(volumeInitRefusals(out))
	entries, readErr := os.ReadDir(dir)
	suite.Require().NoError(readErr)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	suite.Equal([]string{"lost+found", "notebook.ipynb"}, names)
}

// A volume that refuses chown: the work one-shot reports it with the student
// volume's markers, so logVolumeInit logs it at error level.
func (suite *ContainerTestSuite) TestWorkVolumeInitRefusedChownIsReported() {
	defer withVolumeInitConfig()()
	dir := suite.T().TempDir()
	suite.Require().NoError(os.MkdirAll(filepath.Join(dir, "deep", "deeper"), 0o755))

	out, err := runVolumeInit(suite, buildWorkVolumeInitCommand("4242:4242"), dir, "chown")

	suite.NoError(err, out)
	suite.Contains(out, "volume-init refused: root chown exit 1: chown: refused by test stub")
	walk, _ := volumeInitWalkResult(out)
	suite.True(volumeInitWalkFailed(walk), "walk %q", walk)
}
