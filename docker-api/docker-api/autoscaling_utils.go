package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
)

const autoscalingStateName string = "autoscaling.tf"

type TerraformState struct {
	Resources []struct {
		Type      string `json:"type"`
		Name      string `json:"name"`
		Instances []struct {
			Attributes          map[string]Attribute `json:"attributes"`
			SensitiveAttributes []interface{}        `json:"sensitive_attributes"`
			Dependencies        []string             `json:"dependencies"`
		} `json:"instances"`
	} `json:"resources"`
}

type Attribute struct {
	AttributeString string
	AttributeMap    map[string]Attribute
	AttributeList   []Attribute
	AttributeBool   bool
	AttributeFloat  float64
}

func (a *Attribute) UnmarshalJSON(input []byte) error {
	var err error

	var float float64
	err = json.Unmarshal(input, &float)
	if err == nil {
		a.AttributeFloat = float
		return nil
	}

	var text string
	err = json.Unmarshal(input, &text)
	if err == nil {
		a.AttributeString = text
		return nil
	}

	var hashmap map[string]Attribute
	err = json.Unmarshal(input, &hashmap)
	if err == nil {
		a.AttributeMap = hashmap
		return nil
	}

	var list []Attribute
	err = json.Unmarshal(input, &list)
	if err == nil {
		a.AttributeList = list
		return nil
	}

	var boolean bool
	err = json.Unmarshal(input, &boolean)
	if err == nil {
		a.AttributeBool = boolean
		return nil
	}

	return err
}

type AutoscalingUtilsInterface interface {
	buildConfigFromExistingInfra() (*TerraformConfig, error)
}

type AutoscalingUtils struct{}

func (a *AutoscalingUtils) buildConfigFromExistingInfra() (*TerraformConfig, error) {
	terraformConfig := NewTerraformConfig(autoscalingStateName)
	state := &TerraformState{}
	err := getJson(fmt.Sprintf("%s/%s", c.AutoscalingStateBaseUrl, autoscalingStateName), state, true)
	if err != nil {
		return nil, err
	}
	for _, resource := range state.Resources {
		if resource.Type == "openstack_compute_instance_v2" {
			for _, instance := range resource.Instances {
				terraformConfig.NamedWorkers[instance.Attributes["name"].AttributeString] = TerraformNamedWorker{
					InstanceImageId: instance.Attributes["image_id"].AttributeString,
					InstanceType:    instance.Attributes["flavor_name"].AttributeString,
					Name:            instance.Attributes["name"].AttributeString,
					Region:          instance.Attributes["region"].AttributeString,
					Owner:           instance.Attributes["metadata"].AttributeMap["owner"].AttributeString,
					Labels:          extractLabels(instance.Attributes["metadata"].AttributeMap["labels"]),
					RequestDatetime: instance.Attributes["metadata"].AttributeMap["request_datetime"].AttributeString,
				}
			}
		}
	}
	return terraformConfig, nil
}

func extractLabels(attr Attribute) []string {
	labelsStr := attr.AttributeString

	if labelsStr == "" {
		return []string{}
	}

	return strings.Split(labelsStr, ",")
}

type scaleUpOwner struct {
	MinIdleNodesCount int64
	MaxNodesCount     int64
	ManualNodesCount  int64
	InstancesRegions  []InstanceRegions
}

type ScaleUpConfig struct {
	Lock          sync.Mutex
	ScaleUpOwners map[string]scaleUpOwner
	// Loaded is true once a complete list of types was applied, by a push of the back or by the
	// pull at startup. Nothing is destroyed before.
	Loaded bool
	// JoinFailures counts, per type, the VMs that never joined the Swarm.
	JoinFailures joinFailureTracker
}

type InstanceRegions struct {
	InstanceType string
	Regions      []ScalingRegion
}

type ScalingRegion struct {
	ImageId string
	Region  string
}
