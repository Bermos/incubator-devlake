/*
Licensed to the Apache Software Foundation (ASF) under one or more
contributor license agreements.  See the NOTICE file distributed with
this work for additional information regarding copyright ownership.
The ASF licenses this file to You under the Apache License, Version 2.0
(the "License"); you may not use this file except in compliance with
the License.  You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package main

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// newTestGh returns a client for a server that answers the first `fail`
// requests with status and later ones with {"ok":true}.
func newTestGh(t *testing.T, fail int, status int) (*gh, *atomic.Int32) {
	t.Helper()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if int(calls.Add(1)) <= fail {
			http.Error(w, `{"message":"No server is currently available"}`, status)
			return
		}
		w.Write([]byte(`{"ok":true}`))
	}))
	t.Cleanup(srv.Close)
	g := &gh{http: srv.Client(), base: srv.URL + "/", retryWait: func(int) time.Duration { return 0 }}
	return g, &calls
}

func TestGetRetriesTransientErrors(t *testing.T) {
	g, calls := newTestGh(t, 2, http.StatusServiceUnavailable)
	var out struct{ OK bool }
	if err := g.do("GET", "repos/x/y", nil, &out); err != nil {
		t.Fatalf("GET after two 503s: %v", err)
	}
	if !out.OK || calls.Load() != 3 {
		t.Fatalf("got ok=%v after %d calls, want ok after 3", out.OK, calls.Load())
	}
}

func TestGetGivesUpAfterLastAttempt(t *testing.T) {
	g, calls := newTestGh(t, 100, http.StatusBadGateway)
	err := g.do("GET", "repos/x/y", nil, nil)
	if !isStatus(err, http.StatusBadGateway) || calls.Load() != getAttempts {
		t.Fatalf("got %v after %d calls, want 502 after %d", err, calls.Load(), getAttempts)
	}
}

func TestNoRetryForClientErrorsOrWrites(t *testing.T) {
	g, calls := newTestGh(t, 100, http.StatusNotFound)
	if err := g.do("GET", "repos/x/y", nil, nil); !isStatus(err, http.StatusNotFound) || calls.Load() != 1 {
		t.Fatalf("404: got %v after %d calls, want one call", err, calls.Load())
	}
	g, calls = newTestGh(t, 100, http.StatusServiceUnavailable)
	if err := g.do("POST", "repos/x/y/issues/1/comments", map[string]string{"body": "hi"}, nil); err == nil || calls.Load() != 1 {
		t.Fatalf("POST: got %v after %d calls, want one failed call", err, calls.Load())
	}
}
