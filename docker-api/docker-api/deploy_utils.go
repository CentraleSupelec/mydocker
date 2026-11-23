package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"time"

	pb "github.com/centralesupelec/mydocker/docker-api/protobuf"
	"github.com/docker/docker/api/types"
	containerTypes "github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/filters"
	networkTypes "github.com/docker/docker/api/types/network"
	specs "github.com/opencontainers/image-spec/specs-go/v1"
	log "github.com/sirupsen/logrus"
)

type TerraformWorkerConfig struct {
	Count           uint32   `json:"count"`
	InstanceImageId string   `json:"instance_image_id"`
	Labels          []string `json:"labels"`
	RequestDatetime string   `json:"request_datetime"`
}

type TerraformConfig struct {
	InstancePrefix   string                                                   `json:"instance_prefix"`
	CephServiceName  string                                                   `json:"ceph_service_name"`
	Env              string                                                   `json:"env"`
	NbWorkerByRegion map[string]map[string]map[string][]TerraformWorkerConfig `json:"nb_worker_by_region"`
	StateName        string                                                   `json:"-"`
	NamedWorkers     map[string]TerraformNamedWorker                          `json:"named_workers"`
}

func NewTerraformConfig(stateName string) *TerraformConfig {
	t := &TerraformConfig{
		InstancePrefix:   "tf-auto-deploy",
		CephServiceName:  c.CephServiceName,
		Env:              c.Environment,
		NbWorkerByRegion: make(map[string]map[string]map[string][]TerraformWorkerConfig),
		NamedWorkers:     make(map[string]TerraformNamedWorker),
		StateName:        "tfstate.tf",
	}
	if stateName != "" {
		t.StateName = stateName
	}
	return t
}

type TerraformNamedWorker struct {
	InstanceImageId string   `json:"instance_image_id"`
	InstanceType    string   `json:"instance_type"`
	Name            string   `json:"name"`
	Region          string   `json:"region"`
	Owner           string   `json:"owner"`
	Labels          []string `json:"labels"`
	RequestDatetime string   `json:"request_datetime"`
}

const DeployContainerName string = "deploy_container"

type DeployStatus struct {
	Error  string
	Status pb.DeployResponse_Status
	Logs   string
}

func newDeployResponse(d *DeployStatus, requestId string) *pb.DeployResponse {
	return &pb.DeployResponse{
		Id:     requestId,
		Status: d.Status,
		Error:  d.Error,
		Logs:   d.Logs,
	}
}

type deployCallback func(status *DeployStatus) error

var lock = make(chan struct{}, 1)

type SkippedError struct {
	Message string
}

func (e *SkippedError) Error() string {
	return e.Message
}

type deployUtilsDockerClient interface {
	dockerUtilsDockerClient
	ContainerCreate(ctx context.Context, config *containerTypes.Config, hostConfig *containerTypes.HostConfig, networkingConfig *networkTypes.NetworkingConfig, platform *specs.Platform, containerName string) (containerTypes.ContainerCreateCreatedBody, error)
	ContainerInspect(ctx context.Context, container string) (types.ContainerJSON, error)
	ContainerList(ctx context.Context, options types.ContainerListOptions) ([]types.Container, error)
	ContainerLogs(ctx context.Context, container string, options types.ContainerLogsOptions) (io.ReadCloser, error)
	ContainerRemove(ctx context.Context, container string, options types.ContainerRemoveOptions) error
	ContainerStart(ctx context.Context, container string, options types.ContainerStartOptions) error
	ContainerStop(ctx context.Context, containerID string, timeout *time.Duration) error
	ContainerWait(ctx context.Context, container string, condition containerTypes.WaitCondition) (<-chan containerTypes.ContainerWaitOKBody, <-chan error)
}

type DeployUtils struct {
	dockerClient deployUtilsDockerClient
	dockerUtils  *DockerUtils
}

type DeployUtilsInterface interface {
	launchTerraform(terraformConfig *TerraformConfig, callback deployCallback, removeContainerOnError bool) error
	retrieveLogsAndSend(deployContainerId string, response *DeployStatus, callback deployCallback) error
}

func NewDeployUtils(dockerClient deployUtilsDockerClient) *DeployUtils {
	return &DeployUtils{
		dockerClient: dockerClient,
		dockerUtils:  NewDockerUtils(dockerClient),
	}
}

// defaultDeployTimeout is the limit used when DeployTimeout is absent, not a duration, zero
// or negative.
const defaultDeployTimeout = 60 * time.Minute

// deployTimeout is the longest a deploy container may run before launchTerraform stops it.
// It reads the configuration on every call.
func deployTimeout() time.Duration {
	if c.DeployTimeout == "" {
		return defaultDeployTimeout
	}
	timeout, err := time.ParseDuration(c.DeployTimeout)
	if err != nil {
		log.Warnf("DeployTimeout %q is not a duration, using %s", c.DeployTimeout, defaultDeployTimeout)
		return defaultDeployTimeout
	}
	if timeout <= 0 {
		return defaultDeployTimeout
	}
	return timeout
}

// deployTimeoutError is the error sent to the back when a deploy container reaches the limit.
func deployTimeoutError(limit time.Duration) string {
	return fmt.Sprintf(
		"Deployment stopped after reaching the time limit of %s: check the cluster VMs against the Terraform state, "+
			"a stop during terraform apply can leave VMs outside of it",
		limit)
}

// isOlderThan tells whether a container was started more than limit ago. A container whose
// inspect fails or whose start time does not parse is not considered older.
func (d *DeployUtils) isOlderThan(containerID string, limit time.Duration) bool {
	inspected, err := d.dockerClient.ContainerInspect(context.TODO(), containerID)
	if err != nil {
		log.Warnf("Failed to inspect deploy container %s: %s", containerID, err)
		return false
	}
	if inspected.ContainerJSONBase == nil || inspected.State == nil {
		return false
	}
	startedAt, err := time.Parse(time.RFC3339Nano, inspected.State.StartedAt)
	if err != nil {
		log.Warnf("Failed to read the start time %q of deploy container %s: %s", inspected.State.StartedAt, containerID, err)
		return false
	}
	return time.Since(startedAt) > limit
}

func (d *DeployUtils) launchTerraform(terraformConfig *TerraformConfig, callback deployCallback, removeContainerOnError bool) error {
	var err error
	err = d.dockerUtils.pullImage(c.DeployImage, true)
	if err != nil {
		return err
	}
	select {
	case lock <- struct{}{}:
		defer func() { <-lock }()
	default:
		err := &SkippedError{Message: "Locked, waiting before deploying"}
		log.Debugf(err.Error())
		return err
	}
	jsonConfig, err := json.Marshal(terraformConfig)
	if err != nil {
		return err
	}
	// Read before ContainerInspect below shadows the package configuration c.
	limit := deployTimeout()

	// Run deploy container
	log.Debugf("Deploying %s on %s with payload %s", c.Environment, c.DeployImage, string(jsonConfig))
	envVars := []string{
		"TF_VARIABLES=" + string(jsonConfig),
		"ENV=" + c.Environment,
		"STATE_NAME=" + terraformConfig.StateName,
		"RCLONE_S3_TYPE=" + c.RcloneS3Type,
		"RCLONE_S3_PROVIDER=" + c.RcloneS3Provider,
		"RCLONE_S3_ACCESS_KEY_ID=" + c.RcloneS3AccessKeyID,
		"RCLONE_S3_SECRET_ACCESS_KEY=" + c.RcloneS3SecretAccessKey,
		"RCLONE_S3_REGION=" + c.RcloneS3Region,
		"RCLONE_S3_ENDPOINT=" + c.RcloneS3Endpoint,
		"AWS_S3_ENDPOINT=" + c.TerraformAwsS3Endpoint,
		"AWS_REGION=" + c.TerraformRegion,
		"HOSTS_FILE_PATH=" + c.HostsFilePath,
	}
	for _, value := range c.DeployEnvSecrets {
		envVars = append(envVars, value)
	}
	contConfig := &containerTypes.Config{
		Image: c.DeployImage,
		Env:   envVars,
	}

	filtersArgs := filters.NewArgs()
	filtersArgs.Add("name", DeployContainerName)

	containers, err := d.dockerClient.ContainerList(context.TODO(), types.ContainerListOptions{Filters: filtersArgs, All: true})
	if err != nil {
		return err
	}
	if len(containers) > 0 {
		if containers[0].State != "exited" {
			if !d.isOlderThan(containers[0].ID, limit) {
				err := &SkippedError{Message: "A deploy container is already running"}
				log.Debugf(err.Error())
				return err
			}
			// Nobody waits on a container older than the limit any more: stop it so it can be
			// replaced by this deployment.
			log.Warnf("Deploy container %s has been running for more than %s, stopping it", containers[0].ID, limit)
			err = d.dockerClient.ContainerStop(context.TODO(), containers[0].ID, nil)
			if err != nil {
				log.Errorf("Failed to stop the deploy container older than %s: %s", limit, err)
				return err
			}
		}
		err = d.dockerClient.ContainerRemove(
			context.TODO(),
			containers[0].ID,
			types.ContainerRemoveOptions{
				RemoveVolumes: false,
				RemoveLinks:   false,
			},
		)
		if err != nil {
			log.Errorf("Failed to clean before launch %s", err)
			return err
		}
	}

	deployContainer, err := d.dockerClient.ContainerCreate(context.TODO(), contConfig, nil, nil, nil, DeployContainerName)
	if err != nil {
		return err
	}

	err = d.dockerClient.ContainerStart(context.TODO(), deployContainer.ID, types.ContainerStartOptions{})
	if err != nil {
		return err
	}
	deadline := time.NewTimer(limit)
	defer deadline.Stop()

	response := &DeployStatus{
		Status: pb.DeployResponse_RUNNING,
	}
	err = callback(response)
	if err != nil {
		return err
	}
	// Wait for completion and return logs
	statusCh, errCh := d.dockerClient.ContainerWait(context.TODO(), deployContainer.ID, containerTypes.WaitConditionNotRunning)
	ticker := time.NewTicker(5 * time.Second)
	running := true
	timedOut := false
	for running {
		select {
		case err := <-errCh:
			if err != nil {
				response.Error = err.Error()
				response.Status = pb.DeployResponse_ERROR
				errSending := callback(response)
				if errSending != nil {
					return errSending
				}
				running = false
			}
		case <-statusCh:
			ticker.Stop()
			running = false
		case <-deadline.C:
			// Do not wait for ContainerWait after the stop: a failed stop leaves it blocked.
			ticker.Stop()
			running = false
			timedOut = true
			log.Errorf("Deploy container %s reached the time limit of %s, stopping it", deployContainer.ID, limit)
			errStop := d.dockerClient.ContainerStop(context.TODO(), deployContainer.ID, nil)
			if errStop != nil {
				log.Errorf("Failed to stop deploy container %s: %s", deployContainer.ID, errStop)
			}
			response.Status = pb.DeployResponse_ERROR
			response.Error = deployTimeoutError(limit)
		case <-ticker.C:
			errorLogs := d.retrieveLogsAndSend(
				deployContainer.ID,
				response,
				callback)
			if errorLogs != nil {
				return errorLogs
			}
		}
	}

	if response.Status == pb.DeployResponse_RUNNING {
		response.Status = pb.DeployResponse_DONE
	}

	c, err := d.dockerClient.ContainerInspect(context.TODO(), deployContainer.ID)

	// After a timeout the exit code is the one of the stop: the timeout status and error stay.
	if err == nil && !timedOut {
		if c.State.ExitCode != 0 {
			response.Status = pb.DeployResponse_ERROR
			response.Error = c.State.Error
		}
	}

	err = d.retrieveLogsAndSend(
		deployContainer.ID,
		response,
		callback)
	if err != nil {
		return err
	}

	if response.Status != pb.DeployResponse_ERROR || removeContainerOnError {
		err = d.dockerClient.ContainerRemove(
			context.TODO(),
			deployContainer.ID,
			types.ContainerRemoveOptions{
				RemoveVolumes: false,
				RemoveLinks:   false,
			},
		)
	}

	return err
}

func (d *DeployUtils) retrieveLogsAndSend(
	deployContainerId string,
	response *DeployStatus,
	callback deployCallback) error {

	reader, err := d.dockerClient.ContainerLogs(
		context.TODO(), deployContainerId, types.ContainerLogsOptions{ShowStdout: true, ShowStderr: true})
	if err != nil {
		log.Error("failed to read logs for deploy container")
	} else {
		// Closed here rather than after a successful decode, so a decoding error does not leak
		// the stream.
		defer func() { _ = reader.Close() }()
		logs, _, err := readTaskLogs(reader, 0)
		if err != nil {
			log.Error("failed to convert logs for deploy container")
		} else {
			response.Logs = logs
			errSending := callback(response)
			if errSending != nil {
				return errSending
			}
		}
	}
	return nil
}
