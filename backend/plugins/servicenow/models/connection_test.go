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

package models

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	helper "github.com/apache/devlake/helpers/pluginhelper/api"
	"github.com/go-playground/validator/v10"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newOAuthConn(endpoint string) *ServiceNowConn {
	return &ServiceNowConn{
		RestConnection: helper.RestConnection{Endpoint: endpoint},
		BasicAuth:      helper.BasicAuth{Username: "svc-devlake", Password: "s3cret"},
		AuthMethod:     AuthMethodOAuth2Password,
		ClientId:       "client",
		ClientSecret:   "client-secret",
	}
}

func tokenServer(t *testing.T, mints *int32, expiresIn string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/oauth_token.do", r.URL.Path)
		require.Equal(t, http.MethodPost, r.Method)
		require.NoError(t, r.ParseForm())
		if r.PostForm.Get("password") != "s3cret" || r.PostForm.Get("client_secret") != "client-secret" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error_description":"access_denied","error":"server_error"}`))
			return
		}
		assert.Equal(t, "password", r.PostForm.Get("grant_type"))
		assert.Equal(t, "client", r.PostForm.Get("client_id"))
		assert.Equal(t, "svc-devlake", r.PostForm.Get("username"))
		n := atomic.AddInt32(mints, 1)
		_, _ = fmt.Fprintf(w, `{"access_token":"token-%d","refresh_token":"r","scope":"useraccount","token_type":"Bearer","expires_in":%s}`, n, expiresIn)
	}))
}

func TestSetupAuthentication_Basic(t *testing.T) {
	conn := &ServiceNowConn{BasicAuth: helper.BasicAuth{Username: "u", Password: "p"}}
	req, _ := http.NewRequest(http.MethodGet, "https://example.service-now.com/api/now/table/incident", nil)
	require.Nil(t, conn.SetupAuthentication(req))
	assert.Equal(t, "Basic dTpw", req.Header.Get("Authorization"))
}

func TestSetupAuthentication_OAuthMintsOnceAndRefreshesBeforeExpiry(t *testing.T) {
	var mints int32
	server := tokenServer(t, &mints, "1799")
	defer server.Close()
	conn := newOAuthConn(server.URL)

	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	conn.tokenSource = newOAuthTokenSource(conn)
	conn.tokenSource.now = func() time.Time { return now }

	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req, _ := http.NewRequest(http.MethodGet, server.URL, nil)
			assert.Nil(t, conn.SetupAuthentication(req))
			assert.Equal(t, "Bearer token-1", req.Header.Get("Authorization"))
		}()
	}
	wg.Wait()
	assert.Equal(t, int32(1), mints, "concurrent requests share one token")

	// 2 minutes before expiry the token is replaced
	now = now.Add(1799*time.Second - oauthRefreshMargin + time.Second)
	req, _ := http.NewRequest(http.MethodGet, server.URL, nil)
	require.Nil(t, conn.SetupAuthentication(req))
	assert.Equal(t, "Bearer token-2", req.Header.Get("Authorization"))
}

func TestOAuthTokenSource_ShortLivedTokenIsReusedForHalfItsLifetime(t *testing.T) {
	var mints int32
	server := tokenServer(t, &mints, `"60"`)
	defer server.Close()
	source := newOAuthTokenSource(newOAuthConn(server.URL))
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	source.now = func() time.Time { return now }

	_, err := source.Token()
	require.Nil(t, err)
	now = now.Add(29 * time.Second)
	_, err = source.Token()
	require.Nil(t, err)
	assert.Equal(t, int32(1), mints)
	now = now.Add(2 * time.Second)
	_, err = source.Token()
	require.Nil(t, err)
	assert.Equal(t, int32(2), mints)
}

func TestOAuthTokenSource_ReportsTokenEndpointError(t *testing.T) {
	var mints int32
	server := tokenServer(t, &mints, "1799")
	defer server.Close()
	conn := newOAuthConn(server.URL)
	conn.Password = "wrong"
	_, err := newOAuthTokenSource(conn).Token()
	require.NotNil(t, err)
	assert.Contains(t, err.Error(), "HTTP 401")
	assert.Contains(t, err.Error(), "server_error access_denied")
}

func TestOAuthTokenSource_HonorsInsecureSkipVerify(t *testing.T) {
	// a TLS server with a self-signed certificate stands in for a TLS-intercepting proxy
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"access_token":"tls-token","expires_in":1799}`))
	}))
	defer server.Close()

	_, err := newOAuthTokenSourceWithTLS(newOAuthConn(server.URL), false).Token()
	require.NotNil(t, err)
	assert.Contains(t, err.Error(), "certificate")

	token, err := newOAuthTokenSourceWithTLS(newOAuthConn(server.URL), true).Token()
	require.Nil(t, err)
	assert.Equal(t, "tls-token", token)
}

func TestValidateConnection(t *testing.T) {
	v := validator.New()
	basic := ServiceNowConn{
		RestConnection: helper.RestConnection{Endpoint: "https://example.service-now.com"},
		BasicAuth:      helper.BasicAuth{Username: "u", Password: "p"},
	}
	assert.Nil(t, basic.ValidateConnection(v))

	noPassword := basic
	noPassword.Password = ""
	assert.NotNil(t, noPassword.ValidateConnection(v))

	noEndpoint := basic
	noEndpoint.Endpoint = ""
	assert.NotNil(t, noEndpoint.ValidateConnection(v))

	oauth := basic
	oauth.AuthMethod = AuthMethodOAuth2Password
	assert.NotNil(t, oauth.ValidateConnection(v), "client id and secret are required")
	oauth.ClientId, oauth.ClientSecret = "c", "s"
	assert.Nil(t, oauth.ValidateConnection(v))

	unknown := basic
	unknown.AuthMethod = "Kerberos"
	assert.NotNil(t, unknown.ValidateConnection(v))
}

func TestMergeFromRequestKeepsSecretsUnlessChanged(t *testing.T) {
	stored := ServiceNowConnection{ServiceNowConn: *newOAuthConn("https://example.service-now.com")}
	sanitized := stored.Sanitize()
	assert.NotEqual(t, "s3cret", sanitized.Password)
	assert.NotEqual(t, "client-secret", sanitized.ClientSecret)

	target := stored
	require.NoError(t, stored.MergeFromRequest(&target, map[string]interface{}{
		"name":         "snow",
		"password":     sanitized.Password,
		"clientSecret": "",
	}))
	assert.Equal(t, "s3cret", target.Password)
	assert.Equal(t, "client-secret", target.ClientSecret)
	assert.Equal(t, "snow", target.Name)

	require.NoError(t, stored.MergeFromRequest(&target, map[string]interface{}{"password": "new"}))
	assert.Equal(t, "new", target.Password)
}
