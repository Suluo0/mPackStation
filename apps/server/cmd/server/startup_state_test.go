package main

import (
	"errors"
	"testing"
	"time"
)

func TestDatabaseStartupObservation(t *testing.T) {
	for _, test := range []struct {
		observation databaseStartupObservation
		phase       string
	}{
		{databaseStartupObservation{}, "database_check"},
		{databaseStartupObservation{Duration: 15 * time.Minute}, "database_check"},
		{databaseStartupObservation{Finished: true, Err: errors.New("failed integrity check")}, "database_failed"},
		{databaseStartupObservation{Finished: true, Duration: 15 * time.Minute}, "database_ready"},
	} {
		if got := test.observation.phase(); got != test.phase {
			t.Fatalf("phase for %+v: %q, want %q", test.observation, got, test.phase)
		}
	}
}
