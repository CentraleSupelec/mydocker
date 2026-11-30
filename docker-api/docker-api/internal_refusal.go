package main

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/api/types/swarm"
	"github.com/docker/docker/errdefs"
	log "github.com/sirupsen/logrus"
)

// Caddy sits on the internal overlay of noInternet labs, so code in such a lab can reach Caddy and
// ask it for any lab's hostname, including a lab with internet, and drive that lab. Every lab site
// the Go API creates therefore answers 403 to requests from the internal subnets; a browser never
// comes from them (it reaches Caddy through the ingress ports).

// refusalComplete is true once a reconcile pass gave the refusal to every lab site, and turns
// false whenever a pass or a lab start leaves a site without it. noInternet labs start only while
// it is true: an exam lab never starts while another lab could still be driven through Caddy.
var refusalComplete atomic.Bool

// refusalMisses counts lab starts without the refusal, once when the start begins and once when its
// service exists (or the start failed). A pass that saw it change while running may have listed
// services before such a lab existed, so it does not report complete.
var refusalMisses atomic.Int64

// refusalPending counts lab starts without the refusal whose service may not exist yet. The gate
// stays closed while any is pending: no pass can have seen that lab.
var refusalPending atomic.Int64

// refusalGateMu orders a pass's final check and its write of refusalComplete against the end of
// an unprotected start, so a pass cannot reopen the gate after missing a lab created meanwhile.
var refusalGateMu sync.Mutex

// beginUnprotectedStart is called by a lab start that has no subnets to refuse; the start must
// call the returned function once its service exists or the start has failed.
func beginUnprotectedStart() func() {
	refusalPending.Add(1)
	refusalGateMu.Lock()
	refusalMisses.Add(1)
	refusalComplete.Store(false)
	refusalGateMu.Unlock()
	return func() {
		refusalGateMu.Lock()
		refusalMisses.Add(1)
		refusalComplete.Store(false)
		refusalGateMu.Unlock()
		refusalPending.Add(-1)
	}
}

// requireRefusalComplete refuses a noInternet lab while some lab site may lack the refusal: just
// after the Go API starts, before its first pass, after a failed pass, or while a lab without the
// refusal is being created. The next complete pass, within a minute, reopens it.
func requireRefusalComplete() error {
	if !refusalComplete.Load() || refusalPending.Load() > 0 {
		return errors.New("noInternet: the internal-network refusal is not yet on every lab, retry in a minute")
	}
	return nil
}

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
func refusedSubnets(cli refusalLookupClient) []string {
	if c.CaddyInternalNetwork == "" {
		return nil
	}
	subnets, err := lookupRefusedSubnets(cli)
	if err != nil {
		log.Errorf("lab Caddy site starts without the internal-network refusal, the reconcile pass adds it later: %v", err)
	}
	return subnets
}

type refusalLookupClient interface {
	networkInspector
	ServiceList(ctx context.Context, options types.ServiceListOptions) ([]swarm.Service, error)
}

var refusalMatcherLabel = regexp.MustCompile(`^caddy_[0-9]+\.@from_internal\.remote_ip$`)

// subnetsFromLabLabels reads the subnets back from the refusal labels of running labs. They
// survive a Go API restart, which empties the cache.
func subnetsFromLabLabels(cli refusalLookupClient) []string {
	filtersArgs := filters.NewArgs()
	filtersArgs.Add("label", "caddy_ingress_network")
	services, err := cli.ServiceList(context.TODO(), types.ServiceListOptions{Filters: filtersArgs})
	if err != nil {
		return nil
	}
	for _, service := range services {
		for key, value := range service.Spec.Labels {
			if refusalMatcherLabel.MatchString(key) {
				if subnets := strings.Fields(value); len(subnets) > 0 {
					return subnets
				}
			}
		}
	}
	return nil
}

// lookupRefusedSubnets reads the subnets, falling back to the last ones read, then to those on
// running labs' refusal labels; it fails only when none of these gives any.
func lookupRefusedSubnets(cli refusalLookupClient) ([]string, error) {
	subnets, err := internalNetworkSubnets(cli, c.CaddyInternalNetwork)
	if err == nil {
		return subnets, nil
	}
	if cached := cachedSubnets(c.CaddyInternalNetwork); len(cached) > 0 {
		log.Warnf("internal-network refusal uses the last subnets read: %v", err)
		return cached, nil
	}
	if fromLabels := subnetsFromLabLabels(cli); len(fromLabels) > 0 {
		log.Warnf("internal-network refusal uses the subnets on running labs: %v", err)
		rememberSubnets(c.CaddyInternalNetwork, fromLabels)
		return fromLabels, nil
	}
	return nil, err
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
	refusalLookupClient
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
	missesBefore := refusalMisses.Load()
	incomplete := reconcileInternalRefusalPass(cli)
	refusalGateMu.Lock()
	defer refusalGateMu.Unlock()
	if incomplete == "" && (refusalMisses.Load() != missesBefore || refusalPending.Load() > 0) {
		incomplete = "a lab started without the refusal during the pass"
	}
	// Logged only when the reason changes, so a network that does not exist yet does not log
	// every minute.
	if incomplete != lastIncompleteReason {
		if incomplete == "" {
			log.Info("internal-network refusal on every lab: noInternet labs may start")
		} else {
			log.Warnf("internal-network refusal incomplete, noInternet labs refused until a pass completes: %s", incomplete)
		}
		lastIncompleteReason = incomplete
	}
	refusalComplete.Store(incomplete == "")
}

// lastIncompleteReason is only read and written by the reconcile job (gocron singleton mode).
var lastIncompleteReason = "first pass not run"

// reconcileInternalRefusalPass returns why some lab site may still lack the refusal, or "" when
// every one has it.
func reconcileInternalRefusalPass(cli refusalReconcileClient) string {
	refuseFrom, err := lookupRefusedSubnets(cli)
	if err != nil {
		return err.Error()
	}
	filtersArgs := filters.NewArgs()
	filtersArgs.Add("label", "caddy_ingress_network")
	services, err := cli.ServiceList(context.TODO(), types.ServiceListOptions{Filters: filtersArgs})
	if err != nil {
		return fmt.Sprintf("cannot list lab services: %v", err)
	}
	failed := []string{}
	added := 0
	for _, service := range services {
		spec := service.Spec
		if spec.Labels == nil || !applyRefusalLabels(spec.Labels, refuseFrom) {
			continue
		}
		if _, err := cli.ServiceUpdate(context.TODO(), service.ID, service.Meta.Version, spec, types.ServiceUpdateOptions{}); err != nil {
			if errdefs.IsNotFound(err) {
				// Removed since the list: no site left to protect.
				continue
			}
			log.Errorf("internal-network refusal not added to %s, noInternet labs refused until a pass adds it: %v", spec.Name, err)
			failed = append(failed, spec.Name)
			continue
		}
		log.Infof("internal-network refusal added to %s", spec.Name)
		added++
	}
	if len(failed) > 0 {
		return fmt.Sprintf("refusal not added to %s", strings.Join(failed, ", "))
	}
	if added > 0 {
		// Docker has the labels, but Caddy applies them only once its controller has reloaded
		// (seconds). The next pass, a minute later, finds nothing to add and opens the gate.
		return fmt.Sprintf("refusal just added to %d lab(s), waiting for Caddy to reload", added)
	}
	return ""
}
