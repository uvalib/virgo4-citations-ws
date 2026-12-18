package main

import (
	"net/http"
	"net/url"
	"path"
)

type citationType interface {
	Init(*clientContext, string, string)
	Populate(citationParts) error
	Label() string
	ContentType() string
	FileName() string
	Contents() (string, error)
}

type citationParts map[string][]string

type citationsContext struct {
	svc         *serviceContext
	client      *clientContext
	url         string
	v4url       string
	id          string
	parts       citationParts
	initialized bool
}

type serviceResponse struct {
	status int   // http status code
	err    error // error, if any
}

func (s *citationsContext) init(p *serviceContext, c *clientContext) {
	s.svc = p
	s.client = c

	// v4 uses "item", but unAPI uses "id".  these are equivalent identifiers
	s.url = c.ginCtx.Query("item")
	if s.url == "" {
		s.url = c.ginCtx.Query("id")
	}

	if u, err := url.Parse(s.url); err == nil {
		if id := path.Base(u.Path); id != "." && id != "/" {
			s.id = id
			if s.svc.config.URLPrefix != "" {
				s.v4url = s.svc.config.URLPrefix + s.id
			}
		}
	} else {
		s.client.warn("could not parse URL: [%s]", s.url)
	}
}

func (s *citationsContext) log(format string, args ...interface{}) {
	s.client.log(format, args...)
}

func (s *citationsContext) warn(format string, args ...interface{}) {
	s.client.warn(format, args...)
}

func (s *citationsContext) err(format string, args ...interface{}) {
	s.client.err(format, args...)
}

func (s *citationsContext) collectCitationParts() serviceResponse {
	if s.initialized == true {
		return serviceResponse{status: http.StatusOK}
	}

	rec, resp := s.queryPoolRecord()

	if resp.err != nil {
		return resp
	}

	s.parts = make(citationParts)

	for _, field := range rec.Fields {
		if field.CitationPart != "" && field.Value != "" {
			s.parts[field.CitationPart] = append(s.parts[field.CitationPart], field.Value)
		}
	}

	s.initialized = true

	return serviceResponse{status: http.StatusOK}
}

func (s *citationsContext) handleCitationRequest(formats []citationType) serviceResponse {
	resp := s.collectCitationParts()

	if resp.err != nil {
		return resp
	}

	for _, format := range formats {
		format.Init(s.client, s.id, s.v4url)

		if err := format.Populate(s.parts); err != nil {
			return serviceResponse{status: http.StatusInternalServerError, err: err}
		}
	}

	return serviceResponse{status: http.StatusOK}
}
