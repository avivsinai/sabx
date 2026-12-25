package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestFailedSmokeRunRemovesItsItems(t *testing.T) {
	var ran []string
	// Everything fails, also the read-back after the first add.
	fail := func(args ...string) commandReport {
		ran = append(ran, strings.Join(args, " "))
		return commandReport{ExitCode: 1}
	}
	if res := smokeQueue(fail); res.ExitCode == 0 {
		t.Fatal("smokeQueue passed")
	}
	sab := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"status":true}`)
	}))
	defer sab.Close()
	if res := smokeNamedConfig(fail, sab.URL, "apikey"); res.ExitCode == 0 {
		t.Fatal("smokeNamedConfig passed")
	}
	for _, want := range []string{
		"queue purge --search sabx-smoke- --with-data",
		"status orphans delete sabx-smoke-a",
		"queue resume",
		"config delete servers --name sabx-smoke",
		"categories delete sabx-smoke",
		"rss delete sabx-smoke",
	} {
		if !slices.Contains(ran, want) {
			t.Errorf("%q did not run after a failure; ran %q", want, ran)
		}
	}
}
