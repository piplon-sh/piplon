package probe

import (
	"fmt"
	"slices"
)

// groups splits jobs into the units the scheduler ticks: a job compared
// with nothing and compared by nothing on its own, or a direct job first
// followed by the jobs compared with it, in job order. The config already
// enforces the rules; they are checked again so a Scheduler built by hand
// cannot pair the wrong way.
func groups(jobs []Job) ([][]Job, error) {
	byName := make(map[string]Job, len(jobs))
	for _, j := range jobs {
		byName[j.Target] = j
	}
	for _, j := range jobs {
		peer, ok := byName[j.CompareWith]
		switch {
		case j.CompareWith == "":
		case !ok || peer.Target == j.Target:
			return nil, fmt.Errorf("%w: job %s compares with %q, not another job", ErrSetup, j.Target, j.CompareWith)
		case peer.CompareWith != "":
			return nil, fmt.Errorf("%w: job %s compares with %s, itself compared with %s", ErrSetup, j.Target, peer.Target, peer.CompareWith)
		case peer.Interval != j.Interval:
			return nil, fmt.Errorf("%w: job %s and %s have different intervals", ErrSetup, j.Target, peer.Target)
		}
	}
	var out [][]Job
	for _, j := range jobs {
		if j.CompareWith != "" {
			continue
		}
		g := []Job{j}
		for _, c := range jobs {
			if c.CompareWith == j.Target {
				g = append(g, c)
			}
		}
		out = append(out, slices.Clip(g))
	}
	return out, nil
}
