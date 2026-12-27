package passwords

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"syscall"
	"time"
)

func (j journal) load() error {
	if err := syscall.Flock(int(j.file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return errors.New("recovery journal locked")
	}
	scan := bufio.NewScanner(j.file)
	for scan.Scan() {
		var e event
		if json.Unmarshal(scan.Bytes(), &e) != nil || e.Plan != j.plan {
			return errors.New("invalid journal, inspect before continuing")
		}
		if e.Success {
			j.done[e.Step+"/"+e.ID] = true
		}
	}
	if err := scan.Err(); err != nil {
		return err
	}
	if !j.done["plan/"] {
		return errors.New("missing original journal, stop and reconcile")
	}
	return nil
}

func (j journal) record(step, id string, problem error) error {
	e := event{time.Now().UTC(), j.plan, id, step, problem == nil}
	if err := json.NewEncoder(j.file).Encode(e); err != nil {
		return err
	}
	if err := j.file.Sync(); err != nil {
		return err
	}
	if problem == nil {
		j.done[step+"/"+id] = true
	}
	return problem
}

func (j journal) report(users []account) {
	counts := map[string]int{}
	for _, a := range users {
		counts[a.Action]++
		if j.done["reset/"+a.ID] {
			counts["reset"]++
		}
		if j.done["email/"+a.ID] {
			counts["sent"]++
		}
	}
	fmt.Printf(
		"plan=%s users=%d email_eligible=%d manual=%d skipped=%d reset=%d sent=%d logout=%t\n",
		j.plan,
		len(users),
		counts["email"],
		counts["manual"],
		counts["service-account"]+counts["external-or-passwordless"],
		counts["reset"],
		counts["sent"],
		j.done["logout-end/"],
	)
}
