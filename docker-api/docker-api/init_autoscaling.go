package main

import (
	"context"
	"sync"

	pb "github.com/centralesupelec/mydocker/docker-api/protobuf"
	log "github.com/sirupsen/logrus"
)

var scaleUpConfig = ScaleUpConfig{ScaleUpOwners: make(map[string]scaleUpOwner)}
var autoscalingLock sync.Mutex

func (s *server) InitAutoscaling(ctx context.Context, request *pb.InitAutoscalingRequest) (*pb.InitAutoscalingResponse, error) {
	log.Debugf("Received autoscaling init config %v", request.GetOwners())
	owners := make(map[string]scaleUpOwner, len(request.GetOwners()))
	for owner, ownerConfig := range request.GetOwners() { // GPU
		instancesRegions := []InstanceRegions{}
		for _, instanceRegions := range ownerConfig.GetInstancesRegions() {
			regions := []ScalingRegion{}
			for _, region := range instanceRegions.GetRegions() {
				regions = append(regions, ScalingRegion{
					ImageId: region.GetImageId(),
					Region:  region.GetRegion(),
				})
			}
			instancesRegions = append(instancesRegions, InstanceRegions{
				InstanceType: instanceRegions.GetInstanceType(),
				Regions:      regions,
			})
		}
		owners[owner] = scaleUpOwner{
			MinIdleNodesCount: ownerConfig.GetMinIdleNodesCount(),
			MaxNodesCount:     ownerConfig.GetMaxNodesCount(),
			ManualNodesCount:  ownerConfig.GetManualNodesCount(),
			InstancesRegions:  instancesRegions,
		}
	}
	// The back names the type an administrator just created or saved: if its autoscaling was
	// stopped after failed Swarm joins, it starts again. A push naming no type resumes nothing.
	if changedOwner := request.GetChangedOwner(); changedOwner != "" {
		if scaleUpConfig.JoinFailures.resume(changedOwner) {
			log.Infof("Autoscaling resumed for type %s", changedOwner)
		}
	}
	// A push of the back is a complete list.
	_, err := s.applyAutoscalingOwners(owners, false)
	if err != nil {
		return &pb.InitAutoscalingResponse{Error: err.Error()}, nil
	}
	return &pb.InitAutoscalingResponse{}, nil
}
