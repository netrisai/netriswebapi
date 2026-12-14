/*
Copyright 2021. Netris, Inc.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package http

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/ioutil"
	"math/rand"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"

	v2address "github.com/netrisai/netriswebapi/http/addresses/v2"

	"github.com/mitchellh/mapstructure"
	"github.com/sirupsen/logrus"
)

const (
	defaultMaxRetries   = 3
	defaultRetryMinWait = 500 * time.Millisecond
	defaultRetryMaxWait = 10 * time.Second
	// Served by web-service-frontend nginx (error_page 500 502 503 504 /maintenance.html)
	// when the backend is unreachable or restarting.
	maintenanceMarker = "Netris controller is inaccessible due to maintenance"
)

var logger *logrus.Logger

func init() {
	logger = logrus.New()
}

// NewHTTPCredentials .
func NewHTTPCredentials(address, login, password string, timeout int) (*HTTPCred, error) {
	URL, err := url.Parse(strings.TrimSuffix(address, "/"))
	if err != nil {
		return nil, fmt.Errorf("{newHTTPCredentials} %s", err)
	}
	if timeout == 0 {
		timeout = 5
	}
	return &HTTPCred{
		URL: *URL,
		LoginData: loginData{
			Login:    login,
			Password: password,
		},
		Timeout:       timeout,
		RedirectCount: 10,
		MaxRetries:    defaultMaxRetries,
		RetryMinWait:  defaultRetryMinWait,
		RetryMaxWait:  defaultRetryMaxWait,
	}, nil
}

// NewHTTPCredentialsWithCooke .
func NewHTTPCredentialsWithCooke(address, sessionID string, timeout int) (*HTTPCred, error) {
	URL, err := url.Parse(strings.TrimSuffix(address, "/"))
	if err != nil {
		return nil, fmt.Errorf("{NewHTTPCredentialsWithCooke} %s", err)
	}
	if timeout == 0 {
		timeout = 5
	}
	return &HTTPCred{
		URL:           *URL,
		LoginData:     loginData{},
		Cookies:       []http.Cookie{{Name: "connect.sid", Value: sessionID}},
		Timeout:       timeout,
		RedirectCount: 10,
		MaxRetries:    defaultMaxRetries,
		RetryMinWait:  defaultRetryMinWait,
		RetryMaxWait:  defaultRetryMaxWait,
	}, nil
}

// SetRetry configures transient error retries on the HTTP client.
// maxRetries <= 0 disables retries. maxWait <= 0 keeps the current maximum wait.
func (cred *HTTPCred) SetRetry(maxRetries int, maxWait time.Duration) {
	cred.Lock()
	defer cred.Unlock()
	if maxRetries < 0 {
		maxRetries = 0
	}
	cred.MaxRetries = maxRetries
	if maxWait > 0 {
		cred.RetryMaxWait = maxWait
	}
}

var errRequestBuild = errors.New("request build error")

func (cred *HTTPCred) retryConfig() (int, time.Duration, time.Duration, int) {
	cred.Lock()
	defer cred.Unlock()
	maxRetries := cred.MaxRetries
	if maxRetries < 0 {
		maxRetries = 0
	}
	minWait := cred.RetryMinWait
	if minWait <= 0 {
		minWait = defaultRetryMinWait
	}
	maxWait := cred.RetryMaxWait
	if maxWait <= 0 {
		maxWait = defaultRetryMaxWait
	}
	return maxRetries, minWait, maxWait, cred.RedirectCount
}

func retryDelay(attempt int, minWait, maxWait time.Duration) time.Duration {
	if minWait > maxWait {
		minWait = maxWait
	}
	backoff := minWait
	for i := 0; i < attempt && backoff < maxWait; i++ {
		if backoff > maxWait/2 {
			backoff = maxWait
			break
		}
		backoff *= 2
	}
	half := backoff / 2
	if half <= 0 {
		return backoff
	}
	return half + time.Duration(rand.Int63n(int64(half)+1))
}

func isMaintenanceHTML(contentType string, body []byte) bool {
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return false
	}
	if mediaType != "text/html" && mediaType != "application/xhtml+xml" {
		return false
	}
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(body, []byte{0xEF, 0xBB, 0xBF}))
	if len(trimmed) == 0 || trimmed[0] != '<' {
		return false
	}
	lower := bytes.ToLower(trimmed)
	if !bytes.Contains(lower, []byte("<html")) && !bytes.Contains(lower, []byte("<!doctype html")) {
		return false
	}
	return bytes.Contains(body, []byte(maintenanceMarker))
}

func isMaintenanceResponse(statusCode int, contentType string, body []byte) bool {
	switch statusCode {
	case http.StatusInternalServerError, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return isMaintenanceHTML(contentType, body)
	default:
		return false
	}
}

func isPreExecutionMaintenanceResponse(statusCode int, contentType string, body []byte) bool {
	return statusCode == http.StatusServiceUnavailable && isMaintenanceHTML(contentType, body)
}

func isTransientStatus(statusCode int) bool {
	switch statusCode {
	case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	default:
		return false
	}
}

func isConnectionRefused(err error) bool {
	return errors.Is(err, syscall.ECONNREFUSED)
}

func isPermanentRequestError(err error) bool {
	if errors.Is(err, errRequestBuild) {
		return true
	}
	var unknownAuth x509.UnknownAuthorityError
	var certInvalid x509.CertificateInvalidError
	var hostErr x509.HostnameError
	var tlsRecord tls.RecordHeaderError
	return errors.As(err, &unknownAuth) || errors.As(err, &certInvalid) || errors.As(err, &hostErr) || errors.As(err, &tlsRecord)
}

func shouldRetryRequestError(method string, err error) bool {
	if err == nil || isPermanentRequestError(err) {
		return false
	}
	switch strings.ToUpper(method) {
	case http.MethodGet, http.MethodDelete:
		return true
	default:
		return isConnectionRefused(err)
	}
}

func shouldRetryResponse(method string, statusCode int, contentType string, body []byte) bool {
	switch strings.ToUpper(method) {
	case http.MethodGet, http.MethodDelete:
		return isTransientStatus(statusCode) || isMaintenanceResponse(statusCode, contentType, body)
	default:
		return isPreExecutionMaintenanceResponse(statusCode, contentType, body)
	}
}

// InsecureVerify .
func (cred *HTTPCred) InsecureVerify(enable bool) {
	cred.Lock()
	defer cred.Unlock()
	cred.InsecureSkipVerify = enable
}

// CheckAuth checks the user authorized or not
func (cred *HTTPCred) CheckAuth() error {
	reply, err := cred.GetRequest(cred.URL.String() + v2address.Auth)
	if err != nil {
		return fmt.Errorf("{CheckAuth} %s", err)
	}
	if reply.StatusCode == http.StatusOK {
		return nil
	} else if len(reply.Data) > 0 {
		return fmt.Errorf("{CheckAuth} %s", reply.Data)
	}
	return fmt.Errorf("{CheckAuth} not authorized")
}

func (cred *HTTPCred) SetCookie(sessionID string) {
	cred.setCookie(sessionID)
}

func (cred *HTTPCred) setCookie(sessionID string) {
	cred.Lock()
	defer cred.Unlock()
	cred.Cookies = []http.Cookie{{Name: "connect.sid", Value: sessionID}}
}

func (cred *HTTPCred) loginUserOnce(URL string, redirectCounter int) (statusCode int, contentType string, body []byte, err error) {
	reqData := fmt.Sprintf(`{"user": "%s", "password": "%s", "auth_scheme_id": 1}`, cred.LoginData.Login, cred.LoginData.Password)

	req, err := http.NewRequest("POST", URL, bytes.NewBufferString(reqData))
	if err != nil {
		return 0, "", nil, fmt.Errorf("{LoginUser} %w: %w", errRequestBuild, err)
	}

	req.Header.Set("Content-type", "application/json")

	cred.Lock()
	client := cred.createHTTPClient()
	cred.Unlock()
	// Close per-request transport idle connections; remove when rebasing onto shared pooled transport (#60).
	defer client.CloseIdleConnections()

	resp, err := client.Do(req)
	if err != nil {
		return 0, "", nil, fmt.Errorf("{LoginUser} %w", err)
	}

	if resp.StatusCode == 301 && redirectCounter > 0 {
		location, locErr := resp.Location()
		drainAndClose(resp.Body)
		if locErr == nil && location != nil {
			return cred.loginUserOnce(location.String(), redirectCounter-1)
		}
		return resp.StatusCode, "", nil, fmt.Errorf("{LoginUser} invalid redirect: %w", locErr)
	}
	defer resp.Body.Close()

	contentType = resp.Header.Get("Content-Type")
	body, _ = ioutil.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, contentType, body, fmt.Errorf("{LoginUser} Authentication failed")
	}

	cred.Lock()
	var cookies []http.Cookie
	for _, cookie := range resp.Cookies() {
		if cookie.Name == "connect.sid" {
			cred.ConnectSID = cookie.Value
		}
		cookies = append(cookies, *cookie)
	}
	cred.Cookies = cookies
	cred.Unlock()
	return resp.StatusCode, contentType, body, nil
}

// LoginUser login the user and get the cookies for future use
func (cred *HTTPCred) LoginUser() error {
	URL := cred.URL.String() + v2address.Auth
	maxRetries, minWait, maxWait, redirectCount := cred.retryConfig()
	var err error
	for attempt := 0; attempt <= maxRetries; attempt++ {
		var statusCode int
		var contentType string
		var body []byte
		statusCode, contentType, body, err = cred.loginUserOnce(URL, redirectCount)
		if err == nil {
			return nil
		}
		retryable := (statusCode == 0 && !isPermanentRequestError(err)) || isTransientStatus(statusCode) || isMaintenanceResponse(statusCode, contentType, body)
		if !retryable || attempt == maxRetries {
			return err
		}
		time.Sleep(retryDelay(attempt, minWait, maxWait))
	}
	return err
}

// CustomBodyRequest impelements the POST, PUT, UPDATE requests
func (cred *HTTPCred) CustomBodyRequest(method string, address string, data []byte) (reply HTTPReply, err error) {
	return cred.customBodyRequestWithRetry(method, method, address, data, "")
}

// CustomBodyRequest impelements the POST, PUT, UPDATE requests
func (cred *HTTPCred) CustomTextPlainRequest(method string, address string, data []byte) (reply HTTPReply, err error) {
	return cred.customBodyRequestWithRetry(method, method, address, data, "text/plain")
}

// PostRead sends a POST request that only reads data, such as a lookup
func (cred *HTTPCred) PostRead(address string, data []byte) (reply HTTPReply, err error) {
	return cred.customBodyRequestWithRetry(http.MethodPost, http.MethodGet, address, data, "")
}

func (cred *HTTPCred) customBodyRequestWithRetry(method, retryMethod, address string, data []byte, contentType string) (reply HTTPReply, err error) {
	maxRetries, minWait, maxWait, redirectCount := cred.retryConfig()
	hadAmbiguousAttempt := false
	for attempt := 0; attempt <= maxRetries; attempt++ {
		var respContentType string
		reply, respContentType, err = cred.customBodyRequest(method, address, data, redirectCount, contentType)
		if err != nil {
			if attempt < maxRetries && shouldRetryRequestError(retryMethod, err) {
				if !isConnectionRefused(err) && !errors.Is(err, errRequestBuild) {
					hadAmbiguousAttempt = true
				}
				time.Sleep(retryDelay(attempt, minWait, maxWait))
				continue
			}
			return reply, err
		}
		if strings.EqualFold(method, http.MethodDelete) && hadAmbiguousAttempt && reply.StatusCode == http.StatusNotFound {
			reply.StatusCode = http.StatusOK
			reply.Status = "200 OK"
			reply.Data = []byte(`{"isSuccess":true}`)
			return reply, nil
		}
		if attempt < maxRetries && shouldRetryResponse(retryMethod, reply.StatusCode, respContentType, reply.Data) {
			if !isPreExecutionMaintenanceResponse(reply.StatusCode, respContentType, reply.Data) {
				hadAmbiguousAttempt = true
			}
			time.Sleep(retryDelay(attempt, minWait, maxWait))
			continue
		}
		return reply, nil
	}
	return reply, err
}

func (cred *HTTPCred) customBodyRequest(method string, address string, data []byte, redirectCounter int, contentType string) (reply HTTPReply, respContentType string, err error) {
	requestBody := bytes.NewBuffer(data)
	request, err := http.NewRequest(method, address, requestBody)
	if err != nil {
		return reply, "", fmt.Errorf("{CustomBodyRequest} [%s] [%s] %w: %w", method, address, errRequestBuild, err)
	}

	request.Header.Set("Content-type", contentType)

	if contentType == "" {
		request.Header.Set("Content-type", "application/json")
	}

	cred.Lock()
	for _, cookie := range cred.Cookies {
		cook := cookie
		request.AddCookie(&cook)
	}
	client := cred.createHTTPClient()
	cred.Unlock()
	// Close per-request transport idle connections; remove when rebasing onto shared pooled transport (#60).
	defer client.CloseIdleConnections()

	resp, err := client.Do(request)
	if err != nil {
		return reply, "", fmt.Errorf("{CustomBodyRequest} [%s] [%s] %w", method, address, err)
	}

	if resp.StatusCode == 301 && redirectCounter > 0 {
		location, locErr := resp.Location()
		drainAndClose(resp.Body)
		if locErr == nil && location != nil {
			return cred.customBodyRequest(method, location.String(), data, redirectCounter-1, contentType)
		}
		return reply, "", fmt.Errorf("{CustomBodyRequest} [%s] [%s] %w: invalid redirect: %w", method, address, errRequestBuild, locErr)
	}

	reply.StatusCode = resp.StatusCode
	reply.Status = resp.Status
	respContentType = resp.Header.Get("Content-Type")

	defer resp.Body.Close()
	reply.Data, err = ioutil.ReadAll(resp.Body)
	if err != nil {
		return reply, respContentType, fmt.Errorf("{CustomBodyRequest} [%s] [%s] %w", method, address, err)
	}

	return reply, respContentType, nil
}

// Post custom request
func (cred *HTTPCred) Post(address string, data []byte) (reply HTTPReply, err error) {
	return cred.CustomBodyRequest("POST", address, data)
}

// Put custom request
func (cred *HTTPCred) Put(address string, data []byte) (reply HTTPReply, err error) {
	return cred.CustomBodyRequest("PUT", address, data)
}

// Delete custom request
func (cred *HTTPCred) Delete(address string, data []byte) (reply HTTPReply, err error) {
	return cred.CustomBodyRequest("DELETE", address, data)
}

// ParseAPIResponse .
func ParseAPIResponse(data []byte) (*APIResponse, error) {
	var result *APIResponse
	err := json.Unmarshal(data, &result)
	if err != nil {
		return nil, fmt.Errorf("{parseAPIResponse} %s", err)
	}
	return result, nil
}

// Decode .
func Decode(input interface{}, output interface{}) error {
	config := &mapstructure.DecoderConfig{
		Metadata:         nil,
		Result:           output,
		TagName:          "json",
		WeaklyTypedInput: true,
	}

	decoder, err := mapstructure.NewDecoder(config)
	if err != nil {
		return fmt.Errorf("{customDecode} %s", err)
	}

	err = decoder.Decode(input)
	if err != nil {
		return fmt.Errorf("{customDecode} %s", err)
	}
	return err
}

// Get .
func (cred *HTTPCred) Get(address string) (*APIResponse, error) {
	data, err := cred.GetRequest(address)
	if err != nil {
		return nil, fmt.Errorf("{http.Get} %s", err)
	}

	if data.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("{http.Get} %s", data.Data)
	}

	result, err := ParseAPIResponse(data.Data)
	if err != nil {
		return nil, fmt.Errorf("{http.Get} %s", err)
	}
	return result, nil
}

// GetRequest .
func (cred *HTTPCred) GetRequest(address string) (reply HTTPReply, err error) {
	maxRetries, minWait, maxWait, redirectCount := cred.retryConfig()
	for attempt := 0; attempt <= maxRetries; attempt++ {
		var respContentType string
		reply, respContentType, err = cred.getRequest(address, redirectCount)
		if err != nil {
			if attempt < maxRetries && shouldRetryRequestError(http.MethodGet, err) {
				time.Sleep(retryDelay(attempt, minWait, maxWait))
				continue
			}
			return reply, err
		}
		if attempt < maxRetries && shouldRetryResponse(http.MethodGet, reply.StatusCode, respContentType, reply.Data) {
			time.Sleep(retryDelay(attempt, minWait, maxWait))
			continue
		}
		return reply, nil
	}
	return reply, err
}

func (cred *HTTPCred) getRequest(address string, redirectCounter int) (reply HTTPReply, respContentType string, err error) {
	request, err := http.NewRequest("GET", address, nil)
	if err != nil {
		return reply, "", fmt.Errorf("{http.get} [%s] %w: %w", address, errRequestBuild, err)
	}

	request.Header.Set("Content-type", "application/json")
	cred.Lock()
	for _, cookie := range cred.Cookies {
		cook := cookie
		request.AddCookie(&cook)
	}
	client := cred.createHTTPClient()
	cred.Unlock()
	// Close per-request transport idle connections; remove when rebasing onto shared pooled transport (#60).
	defer client.CloseIdleConnections()

	resp, err := client.Do(request)
	if err != nil {
		return reply, "", fmt.Errorf("{http.get} [%s] %w", address, err)
	}

	if resp.StatusCode == 301 && redirectCounter > 0 {
		location, locErr := resp.Location()
		drainAndClose(resp.Body)
		if locErr == nil && location != nil {
			return cred.getRequest(location.String(), redirectCounter-1)
		}
		return reply, "", fmt.Errorf("{http.get} [%s] %w: invalid redirect: %w", address, errRequestBuild, locErr)
	}

	reply.StatusCode = resp.StatusCode
	reply.Status = resp.Status
	respContentType = resp.Header.Get("Content-Type")

	defer resp.Body.Close()
	reply.Data, err = ioutil.ReadAll(resp.Body)
	if err != nil {
		return reply, respContentType, fmt.Errorf("{http.get} [%s] %w", address, err)
	}
	return reply, respContentType, err
}

func drainAndClose(body io.ReadCloser) {
	_, _ = io.Copy(io.Discard, io.LimitReader(body, 64<<10))
	_ = body.Close()
}

func (cred *HTTPCred) createHTTPClient() http.Client {
	tr := &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: cred.InsecureSkipVerify},
	}
	return http.Client{
		Timeout:   time.Duration(time.Duration(cred.Timeout) * time.Second),
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// CheckAuthWithInterval .
func (cred *HTTPCred) CheckAuthWithInterval() {
	ticker := time.NewTicker(5 * time.Second)
	for {
		<-ticker.C
		err := cred.CheckAuth()
		if err != nil {
			logger.Error(err)
			err := cred.LoginUser()
			if err != nil {
				logger.Error(err.Error())
			}
		}
	}
}
