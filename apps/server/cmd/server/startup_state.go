package main

import "time"

type databaseStartupObservation struct {
	Finished bool
	Err      error
	Duration time.Duration
}

func (o databaseStartupObservation) phase() string {
	if !o.Finished {
		return "database_check"
	}
	if o.Err != nil {
		return "database_failed"
	}
	return "database_ready"
}
