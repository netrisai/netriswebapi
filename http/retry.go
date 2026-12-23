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
	"errors"
	"io"
	"math/rand"
	"net"
	"net/http"
	"time"
)

const (
	retryBaseWait       = time.Second
	defaultRetryMaxWait = 30 * time.Second
	maintenanceMessage  = "inaccessible due to maintenance"
	deletedReply        = `{"data":null,"message":"","isSuccess":true,"meta":{"statusCode":200}}`
)

func (cred *HTTPCred) withRetry(method string, send func() (HTTPReply, error)) (HTTPReply, error) {
	repeatable := method == http.MethodGet || method == http.MethodDelete

	for retry := 0; ; retry++ {
		reply, err := send()
		if retry < cred.MaxRetries && shouldRetry(repeatable, reply, err) {
			wait := cred.retryWait(retry)
			logger.Warnf("temporary controller error on %s request (status %d, error %v), retrying in %s", method, reply.StatusCode, err, wait)
			time.Sleep(wait)
			continue
		}
		if retry > 0 && err == nil && method == http.MethodDelete && reply.StatusCode == http.StatusNotFound {
			reply.StatusCode = http.StatusOK
			reply.Status = http.StatusText(http.StatusOK)
			reply.Data = []byte(deletedReply)
		}
		return reply, err
	}
}

func (cred *HTTPCred) retryWait(retry int) time.Duration {
	maxWait := cred.RetryMaxWait
	if maxWait <= 0 {
		maxWait = defaultRetryMaxWait
	}
	wait := retryBaseWait
	for i := 0; i < retry && wait < maxWait; i++ {
		wait *= 2
	}
	if wait > maxWait {
		wait = maxWait
	}
	return wait/2 + time.Duration(rand.Int63n(int64(wait/2)+1))
}

func shouldRetry(repeatable bool, reply HTTPReply, err error) bool {
	if err != nil {
		return isDialError(err) || (repeatable && isConnectionError(err))
	}
	if !repeatable {
		return reply.StatusCode == http.StatusServiceUnavailable && isMaintenancePage(reply.Data)
	}
	switch reply.StatusCode {
	case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return isMaintenancePage(reply.Data)
}

func isMaintenancePage(data []byte) bool {
	return bytes.HasPrefix(bytes.TrimSpace(data), []byte("<")) && bytes.Contains(data, []byte(maintenanceMessage))
}

func isDialError(err error) bool {
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) && dnsErr.IsNotFound {
		return false
	}
	var opErr *net.OpError
	return errors.As(err, &opErr) && opErr.Op == "dial"
}

func isConnectionError(err error) bool {
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return false
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return true
	}
	var opErr *net.OpError
	return errors.As(err, &opErr) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
}
