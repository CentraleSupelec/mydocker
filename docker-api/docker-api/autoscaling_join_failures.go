package main

import "sync"

// joinFailureThreshold is the number of consecutive failed Swarm joins of a type after which
// autoscaling stops creating VMs for that type.
const joinFailureThreshold = 3

// joinFailureTracker keeps, in memory only, the consecutive failed Swarm joins of each type
// (the owner of a VM). The zero value is ready to use, and a Go API restart starts it empty.
type joinFailureTracker struct {
	lock sync.Mutex
	// failures holds, per owner, the VMs counted since the count of the owner was last reset.
	failures map[string][]string
	// counted holds every VM ever counted as a failed join, so that a VM whose destroy failed
	// and that expires again is not counted twice, even after a reset.
	counted map[string]bool
	// joined holds every VM ever seen in the Swarm: only its first sighting resets its owner.
	joined map[string]bool
}

// recordFailure counts a VM of owner that never joined the Swarm. A VM is counted once. It
// returns the number of VMs counted for owner since its count was last reset, and reached true
// only for the call that makes that number reach joinFailureThreshold.
func (t *joinFailureTracker) recordFailure(owner string, node string) (count int, reached bool) {
	t.lock.Lock()
	defer t.lock.Unlock()
	if t.counted == nil {
		t.counted = map[string]bool{}
	}
	if t.failures == nil {
		t.failures = map[string][]string{}
	}
	if t.counted[node] {
		return len(t.failures[owner]), false
	}
	t.counted[node] = true
	t.failures[owner] = append(t.failures[owner], node)
	count = len(t.failures[owner])
	return count, count == joinFailureThreshold
}

// recordJoin notes a VM of owner seen in the Swarm. The first time a VM is seen there, the
// count of its owner goes back to zero; the same VM seen again changes nothing.
func (t *joinFailureTracker) recordJoin(owner string, node string) {
	t.lock.Lock()
	defer t.lock.Unlock()
	if t.joined == nil {
		t.joined = map[string]bool{}
	}
	if t.joined[node] {
		return
	}
	t.joined[node] = true
	delete(t.failures, owner)
}

// resume forgets the count of owner, so that autoscaling creates VMs for it again. The VMs
// already counted or seen in the Swarm stay recorded. It returns whether owner was paused.
func (t *joinFailureTracker) resume(owner string) (wasPaused bool) {
	t.lock.Lock()
	defer t.lock.Unlock()
	wasPaused = len(t.failures[owner]) >= joinFailureThreshold
	delete(t.failures, owner)
	return wasPaused
}

// failureCount is the number of VMs counted for owner since its count was last reset.
func (t *joinFailureTracker) failureCount(owner string) int {
	t.lock.Lock()
	defer t.lock.Unlock()
	return len(t.failures[owner])
}

// failedNodes is the VMs counted for owner since its count was last reset, in counting order.
func (t *joinFailureTracker) failedNodes(owner string) []string {
	t.lock.Lock()
	defer t.lock.Unlock()
	return append([]string(nil), t.failures[owner]...)
}

// isPaused tells whether autoscaling must create no VM for owner: its count reached the threshold.
func (t *joinFailureTracker) isPaused(owner string) bool {
	return t.failureCount(owner) >= joinFailureThreshold
}
