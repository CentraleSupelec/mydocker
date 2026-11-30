package main

import (
	"context"
	pb "github.com/centralesupelec/mydocker/docker-api/protobuf"
	"github.com/docker/docker/api/types"
	"strconv"
)

func (s *server) DelayDeletion(ctx context.Context, request *pb.DelayDeletionRequest) (*pb.DelayDeletionResponse, error) {
	dockerUtils := NewDockerUtils(s.dockerClient)
	service, err := dockerUtils.findService(ctx, request.GetUserID(), request.GetCourseID())
	if err != nil {
		return nil, err
	}
	// Two attempts: the internal-network refusal pass may update the same service's labels
	// between the read and the write ("update out of sequence"); a fresh read then succeeds.
	for attempt := 1; ; attempt++ {
		spec := service.Spec
		for key, value := range request.GetMetadata().GetTags() {
			spec.Labels[key] = value
		}
		_, err = s.dockerClient.ServiceUpdate(ctx, service.ID, service.Meta.Version, spec, types.ServiceUpdateOptions{})
		if err == nil {
			break
		}
		if attempt == 2 {
			return nil, err
		}
		service, err = dockerUtils.findService(ctx, request.GetUserID(), request.GetCourseID())
		if err != nil {
			return nil, err
		}
	}
	response := &pb.DelayDeletionResponse{
		UserID:   request.GetUserID(),
		CourseID: request.GetCourseID(),
	}
	deletionTime, err := strconv.ParseInt(request.GetMetadata().GetTags()["deletionTime"], 10, 64)
	if err == nil {
		response.DeletionTime = deletionTime
		return response, nil
	}
	deletionTime, err = strconv.ParseInt(service.Spec.Labels["deletionTime"], 10, 64)
	if err == nil {
		response.DeletionTime = deletionTime
		return response, nil
	}
	return response, nil
}
