package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/uvalib/virgo4-api/v4api"
	"github.com/uvalib/virgo4-jwt/v4jwt"
)

func (s *citationsContext) urlParseStrict(rawURL string) (*url.URL, error) {
	// meticulously validate item urls passed to this service

	u, err := url.ParseRequestURI(rawURL)
	if err != nil {
		return nil, err
	}

	// ensure the url points to a webpage
	if u.Scheme != "https" && !(s.svc.config.Pools.AllowHTTP == true && u.Scheme == "http") {
		return nil, fmt.Errorf("unsupported scheme: [%s]", u.Scheme)
	}

	// ensure a host is supplied in the url
	if u.Host == "" {
		return nil, fmt.Errorf("missing host")
	}

	// if the host contains a port, validate it with net.SplitHostPort, which will
	// catch things like "hostname:123:456" that slip past url.Parse{,RequestURI}.

	// check whether host contains a port delimiter, ignoring hosts that end in the
	// IPv6 bracket delimiter (because they will contain colons, but not a port):
	if strings.Contains(u.Host, ":") && !strings.HasSuffix(u.Host, "]") {
		_, _, err := net.SplitHostPort(u.Host)
		if err != nil {
			return nil, fmt.Errorf("invalid host/port [%s]: %w", u.Host, err)
		}
	}

	return u, nil
}

func (s *citationsContext) itemURLisFromAllowedHost() bool {
	// check host from provided url against configured whitelist

	u, err := s.urlParseStrict(s.url)
	if err != nil {
		s.warn("item url parsing failed: %s", err.Error())
		return false
	}

	for _, pattern := range s.svc.config.Pools.AllowedHosts {
		re, err := regexp.Compile(pattern)
		if err != nil {
			s.warn("skipping invalid item url allowed host pattern [%s]: %s", pattern, err.Error())
			continue
		}
		if re.MatchString(u.Host) {
			return true
		}
	}

	return false
}

func (s *citationsContext) queryPoolRecord() (*v4api.Record, serviceResponse) {
	var err error

	// validate that the user-provided item url is from an allowed host.
	// otherwise an attacker can abuse this to get a token with IsUVA privileges

	if s.itemURLisFromAllowedHost() == false {
		err = fmt.Errorf("item url is invalid or unsupported")
		s.warn("%s", err.Error())
		return nil, serviceResponse{status: http.StatusBadRequest, err: err}
	}

	// create a short-lived single-use token, (ab)using IsUVA claim to make
	// sure we get all possible info from the pool.

	claims := v4jwt.V4Claims{IsUVA: true}

	token, jwtErr := v4jwt.Mint(claims, time.Duration(s.svc.config.JWT.Expiration)*time.Minute, s.svc.config.JWT.Key)
	if jwtErr != nil {
		err = fmt.Errorf("failed to mint JWT: %s", jwtErr.Error())
		s.err("%s", err.Error())
		return nil, serviceResponse{status: http.StatusInternalServerError, err: err}
	}

	// the citation query parameter is only used by the solr pool, and is not relevant to other pools

	u, parseErr := url.Parse(s.url)
	if parseErr != nil {
		s.log("[POOL] Parse() failed: %s", parseErr.Error())
		err = fmt.Errorf("failed to parse pool url")
		return nil, serviceResponse{status: http.StatusBadRequest, err: err}
	}

	q := u.Query()
	q.Set("citation", "1")
	u.RawQuery = q.Encode()

	req, reqErr := http.NewRequest("GET", u.String(), nil)
	if reqErr != nil {
		s.log("[POOL] NewRequest() failed: %s", reqErr.Error())
		err = fmt.Errorf("failed to create pool record request")
		return nil, serviceResponse{status: http.StatusInternalServerError, err: err}
	}

	req.Header.Set("Authorization", fmt.Sprintf("Bearer %s", token))

	start := time.Now()
	res, resErr := s.svc.pools.client.Do(req)
	elapsedMS := int64(time.Since(start) / time.Millisecond)

	// external service failure logging

	if resErr != nil {
		status := http.StatusBadGateway
		errMsg := resErr.Error()

		var netErr net.Error
		if errors.As(resErr, &netErr) && netErr.Timeout() {
			status = http.StatusGatewayTimeout
			errMsg = fmt.Sprintf("%s timed out", s.url)
		} else if errors.Is(resErr, syscall.ECONNREFUSED) {
			status = http.StatusServiceUnavailable
			errMsg = fmt.Sprintf("%s refused connection", s.url)
		}

		s.log("[POOL] client.Do() failed: %s", resErr.Error())
		s.err("Failed response from %s %s - %d:%s. Elapsed Time: %d (ms)", req.Method, s.url, status, errMsg, elapsedMS)
		err = fmt.Errorf("failed to receive pool record response")
		return nil, serviceResponse{status: status, err: err}
	}

	defer res.Body.Close()

	if res.StatusCode != http.StatusOK {
		errMsg := fmt.Errorf("unexpected status code %d", res.StatusCode)
		s.log("[POOL] unexpected status code %d", res.StatusCode)

		poolStatus := http.StatusBadGateway

		// 404 errors from the pool are likely old bookmarked items that have since become shadowed, or no longer exist
		if res.StatusCode == http.StatusNotFound {
			s.warn("Failed response from %s %s - %d:%s. Elapsed Time: %d (ms)", req.Method, s.url, res.StatusCode, errMsg, elapsedMS)
			poolStatus = http.StatusNotFound
		} else {
			s.err("Failed response from %s %s - %d:%s. Elapsed Time: %d (ms)", req.Method, s.url, res.StatusCode, errMsg, elapsedMS)
		}

		err = fmt.Errorf("received pool record response code %d", res.StatusCode)
		return nil, serviceResponse{status: poolStatus, err: err}
	}

	var rec v4api.Record

	decoder := json.NewDecoder(res.Body)

	// external service failure logging (scenario 2)

	if decErr := decoder.Decode(&rec); decErr != nil {
		s.log("[POOL] Decode() failed: %s", decErr.Error())
		s.err("Failed response from %s %s - %d:%s. Elapsed Time: %d (ms)", req.Method, s.url, http.StatusBadGateway, decErr.Error(), elapsedMS)
		err = fmt.Errorf("failed to decode pool record response")
		return nil, serviceResponse{status: http.StatusBadGateway, err: err}
	}

	// external service success logging

	s.log("Successful pool record response from %s %s. Elapsed Time: %d (ms)", req.Method, s.url, elapsedMS)

	return &rec, serviceResponse{status: http.StatusOK}
}
