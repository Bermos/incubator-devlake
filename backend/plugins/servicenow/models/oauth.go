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
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/apache/devlake/core/config"
	"github.com/apache/devlake/core/errors"
)

const (
	oauthTokenPath       = "oauth_token.do"
	oauthRequestTimeout  = 30 * time.Second
	oauthDefaultTokenTTL = 30 * time.Minute // ServiceNow's default access token lifespan
	// refresh the token this long before it expires, so that a request built
	// right before the expiry does not reach ServiceNow with a stale token
	oauthRefreshMargin    = 2 * time.Minute
	maxOAuthResponseBytes = 64 * 1024
)

// oauthTokenSource mints access tokens with the OAuth 2.0 resource owner password
// credentials grant against <endpoint>/oauth_token.do and caches them until shortly
// before they expire. It is safe for concurrent use by the async api client.
//
// A new token is minted with the password grant rather than with the refresh token:
// the password is stored anyway, and it keeps working when the refresh token lifespan
// configured on the OAuth application is shorter than a long collection.
type oauthTokenSource struct {
	conn       *ServiceNowConn
	httpClient *http.Client
	now        func() time.Time

	mu        sync.Mutex
	token     string
	refreshAt time.Time
}

func newOAuthTokenSource(conn *ServiceNowConn) *oauthTokenSource {
	return newOAuthTokenSourceWithTLS(conn, config.GetConfig().GetBool("IN_SECURE_SKIP_VERIFY"))
}

// newOAuthTokenSourceWithTLS builds the token client with the same proxy and TLS
// settings as DevLake's api client (helpers/pluginhelper/api.NewApiClient), so that
// the token request works wherever the Table API requests do, e.g. behind a
// TLS-intercepting proxy with IN_SECURE_SKIP_VERIFY=true.
func newOAuthTokenSourceWithTLS(conn *ServiceNowConn, insecureSkipVerify bool) *oauthTokenSource {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if insecureSkipVerify {
		transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} // #nosec G402 -- opt-in via IN_SECURE_SKIP_VERIFY, same as the api client
	}
	if conn.Proxy != "" {
		if proxyUrl, err := url.Parse(conn.Proxy); err == nil {
			transport.Proxy = http.ProxyURL(proxyUrl)
		}
	}
	return &oauthTokenSource{
		conn:       conn,
		httpClient: &http.Client{Timeout: oauthRequestTimeout, Transport: transport},
		now:        time.Now,
	}
}

// Token returns a valid access token, minting a new one when needed
func (s *oauthTokenSource) Token() (string, errors.Error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.token != "" && s.now().Before(s.refreshAt) {
		return s.token, nil
	}
	token, ttl, err := s.mint()
	if err != nil {
		return "", err
	}
	margin := oauthRefreshMargin
	if margin > ttl/2 {
		margin = ttl / 2
	}
	s.token = token
	s.refreshAt = s.now().Add(ttl - margin)
	return s.token, nil
}

func (s *oauthTokenSource) mint() (string, time.Duration, errors.Error) {
	form := url.Values{}
	form.Set("grant_type", "password")
	form.Set("client_id", s.conn.ClientId)
	form.Set("client_secret", s.conn.ClientSecret)
	form.Set("username", s.conn.Username)
	form.Set("password", s.conn.Password)

	ctx, cancel := context.WithTimeout(context.Background(), oauthRequestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.conn.GetEndpoint()+oauthTokenPath, strings.NewReader(form.Encode()))
	if err != nil {
		return "", 0, errors.Convert(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	res, err := s.httpClient.Do(req)
	if err != nil {
		return "", 0, errors.Default.Wrap(err, "failed to request a ServiceNow OAuth access token")
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, maxOAuthResponseBytes))
	if err != nil {
		return "", 0, errors.Convert(err)
	}
	if res.StatusCode != http.StatusOK {
		// ServiceNow answers 401 for wrong credentials and wrong client id/secret alike
		return "", 0, errors.HttpStatus(res.StatusCode).New(fmt.Sprintf(
			"failed to get a ServiceNow OAuth access token (HTTP %d): %s", res.StatusCode, oauthErrorDetail(body)))
	}
	var result struct {
		AccessToken string      `json:"access_token"`
		ExpiresIn   json.Number `json:"expires_in"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return "", 0, errors.Default.Wrap(err, "failed to decode the ServiceNow OAuth token response")
	}
	if result.AccessToken == "" {
		return "", 0, errors.Default.New("ServiceNow returned an empty OAuth access token")
	}
	ttl := oauthDefaultTokenTTL
	if seconds, err := result.ExpiresIn.Int64(); err == nil && seconds > 0 {
		ttl = time.Duration(seconds) * time.Second
	}
	return result.AccessToken, ttl, nil
}

func oauthErrorDetail(body []byte) string {
	var payload struct {
		Error            string `json:"error"`
		ErrorDescription string `json:"error_description"`
	}
	if json.Unmarshal(body, &payload) == nil && (payload.Error != "" || payload.ErrorDescription != "") {
		return strings.TrimSpace(payload.Error + " " + payload.ErrorDescription)
	}
	return "unexpected token endpoint response"
}
