package flashbrowse

import (
	"sync"
	"time"
)

// stoppedProcesses remembers the descendants of one child across the grace
// period between SIGTERM and SIGKILL.
//
// The list has to be taken when the first signal is sent and kept: the
// flashbrowse CLI exists to keep a browser alive, and a child that answers
// SIGTERM by exiting reparents its own children, so anything named after it is
// gone is named too late. It is also the only way the escalation reaches a
// descendant that ignored SIGTERM once the child it belonged to has exited.
type stoppedProcesses struct {
	mu    sync.Mutex
	pids  []int
	began time.Time
}

// record takes the child's descendants, once, when it is first signalled.
func (s *stoppedProcesses) record(pid int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.began.IsZero() {
		s.began = time.Now()
	}
	for _, descendant := range descendantsOf(pid) {
		known := false
		for _, seen := range s.pids {
			if seen == descendant {
				known = true
				break
			}
		}
		if !known {
			s.pids = append(s.pids, descendant)
		}
	}
}

// signal sends one signal to every recorded descendant.
func (s *stoppedProcesses) signal(force bool) {
	s.mu.Lock()
	pids := append([]int(nil), s.pids...)
	s.mu.Unlock()
	for _, pid := range pids {
		signalProcess(pid, force)
	}
}

// survivors reports whether any recorded descendant is still running.
func (s *stoppedProcesses) survivors() bool {
	s.mu.Lock()
	pids := append([]int(nil), s.pids...)
	s.mu.Unlock()
	for _, pid := range pids {
		if processAlive(pid) {
			return true
		}
	}
	return false
}

// escalateOnClock kills whatever is left of the recorded descendants once the
// grace period has passed, without waiting for the child to still be there.
func (s *stoppedProcesses) escalateOnClock(grace time.Duration) {
	s.mu.Lock()
	began := s.began
	s.mu.Unlock()
	if began.IsZero() || !s.survivors() {
		return
	}
	if remaining := grace - time.Since(began); remaining > 0 {
		time.Sleep(remaining)
	}
	s.signal(true)
}
