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

// maxAfterLimitCallTime bounds each Docker call made once the limit is reached (the stop, the
// inspect, the last log read and the removal each get their own time) and each call of the
// recovery of a deploy container older than the limit, so a daemon that stops answering
// cannot hold the deploy lock for ever, and one stalled call does not use up the time of the
// next one.
const maxAfterLimitCallTime = time.Minute

// minAfterLimitCallTime is the least time each of those calls gets, whatever the limit: a
// very short limit (a valid "1ns") must not give the stop a context that is over before the
// request reaches Docker.
const minAfterLimitCallTime = 2 * time.Second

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

// afterLimitCallTime is how long each Docker call made after the limit, or during the
// recovery of an old deploy container, may take: the limit itself, kept between
// minAfterLimitCallTime and maxAfterLimitCallTime.
func afterLimitCallTime(limit time.Duration) time.Duration {
	if limit < minAfterLimitCallTime {
		return minAfterLimitCallTime
	}
	if limit > maxAfterLimitCallTime {
		return maxAfterLimitCallTime
	}
	return limit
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
	ctx, cancel := context.WithTimeout(context.Background(), afterLimitCallTime(limit))
	inspected, err := d.dockerClient.ContainerInspect(ctx, containerID)
	cancel()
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

// waitForContainer runs ContainerWait in its own goroutine and forwards its result, so a wait
// request that stalls before handing out its channels cannot keep launchTerraform from
// reaching the limit. The request uses waitCtx, so it ends with the limit at the latest; an
// error caused by that context ending is not forwarded, the limit handles it. The goroutine
// ends when quit is closed.
func (d *DeployUtils) waitForContainer(
	waitCtx context.Context,
	containerID string,
	quit <-chan struct{}) (<-chan containerTypes.ContainerWaitOKBody, <-chan error) {

	statusOut := make(chan containerTypes.ContainerWaitOKBody, 1)
	errOut := make(chan error, 1)
	go func() {
		statusCh, errCh := d.dockerClient.ContainerWait(waitCtx, containerID, containerTypes.WaitConditionNotRunning)
		select {
		case status := <-statusCh:
			statusOut <- status
		case err := <-errCh:
			if err != nil && waitCtx.Err() == nil {
				errOut <- err
			}
		case <-quit:
		}
	}()
	return statusOut, errOut
}

// progressResult is the outcome of one periodic log send.
type progressResult struct {
	logs string
	sent bool
	err  error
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
		// The clean-up calls are bounded: a Docker request that never answers here must not
		// hold the lock and turn every later launch into a skip.
		cleanCtx, cancelClean := context.Background(), func() {}
		if containers[0].State != "exited" {
			if !d.isOlderThan(containers[0].ID, limit) {
				err := &SkippedError{Message: "A deploy container is already running"}
				log.Debugf(err.Error())
				return err
			}
			// Nobody waits on a container older than the limit any more: stop it so it can be
			// replaced by this deployment.
			log.Warnf("Deploy container %s has been running for more than %s, stopping it", containers[0].ID, limit)
			stopCtx, cancelStop := context.WithTimeout(context.Background(), afterLimitCallTime(limit))
			err = d.dockerClient.ContainerStop(stopCtx, containers[0].ID, nil)
			cancelStop()
			if err != nil {
				log.Errorf("Failed to stop the deploy container older than %s: %s", limit, err)
				return err
			}
			cleanCtx, cancelClean = context.WithTimeout(context.Background(), afterLimitCallTime(limit))
		}
		err = d.dockerClient.ContainerRemove(
			cleanCtx,
			containers[0].ID,
			types.ContainerRemoveOptions{
				RemoveVolumes: false,
				RemoveLinks:   false,
			},
		)
		cancelClean()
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
	// The limit runs from here. Its context also bounds the wait request and the periodic log
	// reads, so a Docker request that stops answering cannot keep the wait from reaching the
	// limit.
	waitCtx, cancelWait := context.WithTimeout(context.Background(), limit)
	defer cancelWait()

	response := &DeployStatus{
		Status: pb.DeployResponse_RUNNING,
	}
	err = callback(response)
	if err != nil {
		return err
	}

	// The periodic log sends run in their own goroutine, one at a time, on a copy of the
	// response: a send that blocks (the back stops reading the stream) cannot keep the limit
	// from stopping the container. progressDone is nil when no send is in flight.
	var progressDone chan progressResult
	takeProgress := func(res progressResult) {
		progressDone = nil
		if res.sent {
			response.Logs = res.logs
		}
	}
	// waitProgress waits for the send in flight, if any, so the callback is never called by
	// two goroutines at once. With a bound above zero it gives up after it and tells so.
	waitProgress := func(bound time.Duration) (bool, error) {
		if progressDone == nil {
			return true, nil
		}
		var expired <-chan time.Time
		if bound > 0 {
			timer := time.NewTimer(bound)
			defer timer.Stop()
			expired = timer.C
		}
		select {
		case res := <-progressDone:
			takeProgress(res)
			return true, res.err
		case <-expired:
			return false, nil
		}
	}

	// Wait for completion and return logs
	quitWait := make(chan struct{})
	defer close(quitWait)
	statusCh, errCh := d.waitForContainer(waitCtx, deployContainer.ID, quitWait)
	ticker := time.NewTicker(5 * time.Second)
	running := true
	timedOut := false
	for running {
		select {
		case err := <-errCh:
			if err != nil {
				if _, errProgress := waitProgress(0); errProgress != nil {
					return errProgress
				}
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
		case <-waitCtx.Done():
			// Do not wait for ContainerWait after the stop: a failed stop leaves it blocked.
			ticker.Stop()
			running = false
			timedOut = true
			log.Errorf("Deploy container %s reached the time limit of %s, stopping it", deployContainer.ID, limit)
			stopCtx, cancelStop := context.WithTimeout(context.Background(), afterLimitCallTime(limit))
			errStop := d.dockerClient.ContainerStop(stopCtx, deployContainer.ID, nil)
			cancelStop()
			if errStop != nil {
				log.Errorf("Failed to stop deploy container %s: %s", deployContainer.ID, errStop)
			}
			response.Status = pb.DeployResponse_ERROR
			response.Error = deployTimeoutError(limit)
		case res := <-progressDone:
			takeProgress(res)
			if res.err != nil {
				return res.err
			}
		case <-ticker.C:
			if progressDone != nil {
				// The previous send is still in flight: skip this one.
				break
			}
			progressDone = make(chan progressResult, 1)
			go func(done chan<- progressResult, status DeployStatus) {
				sent, errLogs := d.sendLogs(waitCtx, deployContainer.ID, &status, callback)
				done <- progressResult{logs: status.Logs, sent: sent, err: errLogs}
			}(progressDone, *response)
		}
	}

	// The callback may be called again only once the periodic send in flight has ended. After
	// a timeout that wait is bounded: a send still blocked after it means the stream is stuck,
	// the final send is then given up so the lock is released.
	callbackFree := true
	if timedOut {
		finished, errProgress := waitProgress(afterLimitCallTime(limit))
		if !finished {
			callbackFree = false
			log.Errorf("A log send of deploy container %s is still blocked after the time limit, the time limit error is not sent", deployContainer.ID)
		} else if errProgress != nil {
			log.Errorf("Failed to send the logs of deploy container %s: %s", deployContainer.ID, errProgress)
		}
	} else if _, errProgress := waitProgress(0); errProgress != nil {
		return errProgress
	}

	if response.Status == pb.DeployResponse_RUNNING {
		response.Status = pb.DeployResponse_DONE
	}

	// After a timeout each remaining Docker call is bounded on its own, so a call that stalls
	// until its deadline leaves the next one its full time.
	endCallCtx := func() (context.Context, context.CancelFunc) {
		if timedOut {
			return context.WithTimeout(context.Background(), afterLimitCallTime(limit))
		}
		return context.TODO(), func() {}
	}

	inspectCtx, cancelInspect := endCallCtx()
	c, err := d.dockerClient.ContainerInspect(inspectCtx, deployContainer.ID)
	cancelInspect()

	// After a timeout the exit code is the one of the stop: the timeout status and error stay.
	if err == nil && !timedOut {
		if c.State.ExitCode != 0 {
			response.Status = pb.DeployResponse_ERROR
			response.Error = c.State.Error
		}
	}

	if callbackFree {
		logsCtx, cancelLogs := endCallCtx()
		sent, err := d.sendLogs(
			logsCtx,
			deployContainer.ID,
			response,
			callback)
		cancelLogs()
		if timedOut {
			// The ERROR must reach the back even when the logs cannot be read.
			if err == nil && !sent {
				err = callback(response)
			}
			if err != nil {
				log.Errorf("Failed to send the time limit error of deploy container %s: %s", deployContainer.ID, err)
			}
		} else if err != nil {
			return err
		}
	}

	if response.Status != pb.DeployResponse_ERROR || removeContainerOnError {
		removeCtx, cancelRemove := endCallCtx()
		err = d.dockerClient.ContainerRemove(
			removeCtx,
			deployContainer.ID,
			types.ContainerRemoveOptions{
				RemoveVolumes: false,
				RemoveLinks:   false,
			},
		)
		cancelRemove()
	} else {
		err = nil
	}

	if timedOut {
		// The ERROR already went through the callback: a returned error would make the caller
		// send a second message with no status.
		if err != nil {
			log.Errorf("Failed to remove deploy container %s after the time limit: %s", deployContainer.ID, err)
		}
		return nil
	}
	return err
}

func (d *DeployUtils) retrieveLogsAndSend(
	deployContainerId string,
	response *DeployStatus,
	callback deployCallback) error {

	_, err := d.sendLogs(context.TODO(), deployContainerId, response, callback)
	return err
}

// sendLogs reads the logs of the deploy container into response and sends it. It tells
// whether the response was sent: it is not when the logs cannot be read, which is only
// logged. The error is the one of the callback.
func (d *DeployUtils) sendLogs(
	ctx context.Context,
	deployContainerId string,
	response *DeployStatus,
	callback deployCallback) (bool, error) {

	reader, err := d.dockerClient.ContainerLogs(
		ctx, deployContainerId, types.ContainerLogsOptions{ShowStdout: true, ShowStderr: true})
	if err != nil {
		log.Error("failed to read logs for deploy container")
		return false, nil
	}
	// Closed here rather than after a successful decode, so a decoding error does not leak
	// the stream.
	defer func() { _ = reader.Close() }()
	logs, _, err := readTaskLogs(reader, 0)
	if err != nil {
		log.Error("failed to convert logs for deploy container")
		return false, nil
	}
	response.Logs = logs
	return true, callback(response)
}
