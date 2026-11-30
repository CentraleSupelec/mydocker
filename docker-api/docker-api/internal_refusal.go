package main

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/api/types/swarm"
	log "github.com/sirupsen/logrus"
)

// Caddy sits on the internal overlay of noInternet labs, so code in such a lab can reach Caddy and
// ask it for any lab's hostname, including a lab with internet, and drive that lab. Every lab site
// the Go API creates therefore answers 403 to requests from the internal subnets; a browser never
// comes from them (it reaches Caddy through the ingress ports).

// internalSubnetCache keeps the last subnets read from the internal overlay. They cannot change
// while Caddy is attached to the network, so a failed inspect falls back to them.
var internalSubnetCache = struct {
	sync.Mutex
	network string
	subnets []string
}{}

func rememberSubnets(network string, subnets []string) {
	internalSubnetCache.Lock()
	defer internalSubnetCache.Unlock()
	internalSubnetCache.network = network
	internalSubnetCache.subnets = append([]string(nil), subnets...)
}

func cachedSubnets(network string) []string {
	internalSubnetCache.Lock()
	defer internalSubnetCache.Unlock()
	if internalSubnetCache.network != network {
		return nil
	}
	return append([]string(nil), internalSubnetCache.subnets...)
}

func subnetsOf(resource types.NetworkResource) []string {
	var subnets []string
	for _, ipam := range resource.IPAM.Config {
		if ipam.Subnet != "" {
			subnets = append(subnets, ipam.Subnet)
		}
	}
	return subnets
}

// requireInternalNetwork refuses a noInternet lab unless its network was created with
// --internal: a misconfigured CaddyInternalNetwork would otherwise give the lab egress. It returns
// the network's subnets, so the start needs one inspect.
func requireInternalNetwork(inspector networkInspector, network string) ([]string, error) {
	resource, err := inspector.NetworkInspect(context.TODO(), network, types.NetworkInspectOptions{})
	if err != nil {
		return nil, fmt.Errorf("noInternet: cannot inspect network %s: %w", network, err)
	}
	if !resource.Internal {
		return nil, fmt.Errorf("noInternet: network %s is not internal", network)
	}
	subnets := subnetsOf(resource)
	if len(subnets) > 0 {
		rememberSubnets(network, subnets)
	}
	return subnets, nil
}

// internalNetworkSubnets returns the subnets of the internal overlay and remembers them.
func internalNetworkSubnets(inspector networkInspector, network string) ([]string, error) {
	resource, err := inspector.NetworkInspect(context.TODO(), network, types.NetworkInspectOptions{})
	if err != nil {
		return nil, fmt.Errorf("cannot inspect network %s: %w", network, err)
	}
	subnets := subnetsOf(resource)
	if len(subnets) == 0 {
		return nil, fmt.Errorf("network %s has no subnet", network)
	}
	rememberSubnets(network, subnets)
	return subnets, nil
}

// refusedSubnets returns the subnets every lab's Caddy site must refuse: none while
// CaddyInternalNetwork is unset. When the inspect fails it falls back to the last subnets read;
// with none, the lab starts without the rule (the feature never blocks an ordinary lab) and the
// reconcile pass adds it once the network can be read.
func refusedSubnets(inspector networkInspector) []string {
	if c.CaddyInternalNetwork == "" {
		return nil
	}
	subnets, err := internalNetworkSubnets(inspector, c.CaddyInternalNetwork)
	if err == nil {
		return subnets
	}
	if cached := cachedSubnets(c.CaddyInternalNetwork); len(cached) > 0 {
		log.Warnf("internal-network refusal uses the last subnets read: %v", err)
		return cached
	}
	log.Errorf("lab Caddy site starts without the internal-network refusal, the reconcile pass adds it later: %v", err)
	return nil
}

var portToCaddyIndexLabel = regexp.MustCompile(`^port_[0-9]+_caddy_index$`)

// applyRefusalLabels sets the refusal on every site the Go API wrote in these labels (one per
// port_<n>_caddy_index label) and reports whether a label changed.
func applyRefusalLabels(labels map[string]string, refuseFrom []string) bool {
	if len(refuseFrom) == 0 {
		return false
	}
	want := strings.Join(refuseFrom, " ")
	var indexes []int
	for key, value := range labels {
		if !portToCaddyIndexLabel.MatchString(key) {
			continue
		}
		index, err := strconv.Atoi(value)
		if err != nil {
			continue
		}
		if _, ok := labels[fmt.Sprintf(CADDY_KEY, index)]; ok {
			indexes = append(indexes, index)
		}
	}
	sort.Ints(indexes)
	changed := false
	for _, index := range indexes {
		matcher := fmt.Sprintf(CADDY_FROM_INTERNAL_MATCHER_KEY, index)
		respond := fmt.Sprintf(CADDY_FROM_INTERNAL_RESPOND_KEY, index)
		if labels[matcher] != want || labels[respond] != CADDY_FROM_INTERNAL_RESPOND_VALUE {
			labels[matcher] = want
			labels[respond] = CADDY_FROM_INTERNAL_RESPOND_VALUE
			changed = true
		}
	}
	return changed
}

type refusalReconcileClient interface {
	networkInspector
	ServiceList(ctx context.Context, options types.ServiceListOptions) ([]swarm.Service, error)
	ServiceUpdate(ctx context.Context, serviceID string, version swarm.Version, service swarm.ServiceSpec, options types.ServiceUpdateOptions) (types.ServiceUpdateResponse, error)
}

// reconcileInternalRefusal adds the refusal to every lab site that lacks it: labs started before
// this version, or while the internal network could not be read. It updates the service labels
// only, like DelayDeletion: Swarm does not restart the task, and Caddy reloads the site. A failed
// update is retried by the next pass.
func reconcileInternalRefusal(cli refusalReconcileClient) {
	if c.CaddyInternalNetwork == "" {
		return
	}
	refuseFrom := refusedSubnets(cli)
	if len(refuseFrom) == 0 {
		return
	}
	filtersArgs := filters.NewArgs()
	filtersArgs.Add("label", "caddy_ingress_network")
	services, err := cli.ServiceList(context.TODO(), types.ServiceListOptions{Filters: filtersArgs})
	if err != nil {
		log.Warnf("internal-network refusal: cannot list lab services, next pass retries: %v", err)
		return
	}
	for _, service := range services {
		spec := service.Spec
		if spec.Labels == nil || !applyRefusalLabels(spec.Labels, refuseFrom) {
			continue
		}
		if _, err := cli.ServiceUpdate(context.TODO(), service.ID, service.Meta.Version, spec, types.ServiceUpdateOptions{}); err != nil {
			log.Warnf("internal-network refusal not added to %s, next pass retries: %v", spec.Name, err)
			continue
		}
		log.Infof("internal-network refusal added to %s", spec.Name)
	}
}
