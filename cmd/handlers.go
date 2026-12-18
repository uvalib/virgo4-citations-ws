package main

import (
	"encoding/xml"
	"mime"
	"net/http"
	"regexp"
	"strings"

	"github.com/gin-gonic/gin"
)

func (p *serviceContext) citationHandler(c *clientContext, json bool, citations []citationType) {
	s := citationsContext{}
	s.init(p, c)

	c.logRequest()
	resp := s.handleCitationRequest(citations)
	c.logResponse(resp)

	if resp.err != nil {
		c.ginCtx.String(resp.status, resp.err.Error())
		return
	}

	// single non-json or inline citation uses configured values
	if (json == false || s.client.opts.inline == true) && len(citations) == 1 {
		s.serveSingleCitation(citations[0])
		return
	}

	s.serveMultipleCitations(citations)
}

func (p *serviceContext) allHandler(c *gin.Context) {
	cl := clientContext{}
	cl.init(p, c)

	p.citationHandler(&cl, true, []citationType{
		newMlaEncoder(p.config.Formats.MLA, true),
		newApaEncoder(p.config.Formats.APA, true),
		newCmsEncoder(p.config.Formats.CMS, true),
		newLbbEncoder(p.config.Formats.LBB, true),
	})
}

func (p *serviceContext) apaHandler(c *gin.Context) {
	cl := clientContext{}
	cl.init(p, c)

	p.citationHandler(&cl, true, []citationType{newApaEncoder(p.config.Formats.APA, true)})
}

func (p *serviceContext) citeAsHandler(c *gin.Context) {
	cl := clientContext{}
	cl.init(p, c)

	p.citationHandler(&cl, true, []citationType{newCiteAsEncoder(p.config.Formats.CiteAs)})
}

func (p *serviceContext) cmsHandler(c *gin.Context) {
	cl := clientContext{}
	cl.init(p, c)

	p.citationHandler(&cl, true, []citationType{newCmsEncoder(p.config.Formats.CMS, true)})
}

func (p *serviceContext) lbbHandler(c *gin.Context) {
	cl := clientContext{}
	cl.init(p, c)

	p.citationHandler(&cl, true, []citationType{newLbbEncoder(p.config.Formats.LBB, true)})
}

func (p *serviceContext) mlaHandler(c *gin.Context) {
	cl := clientContext{}
	cl.init(p, c)

	p.citationHandler(&cl, true, []citationType{newMlaEncoder(p.config.Formats.MLA, true)})
}

func (p *serviceContext) risHandler(c *gin.Context) {
	cl := clientContext{}
	cl.init(p, c)

	p.citationHandler(&cl, false, []citationType{newRisEncoder(p.config.Formats.RIS)})
}

func (p *serviceContext) unapiHandler(c *gin.Context) {
	id := c.Query("id")
	format := c.Query("format")

	// no params: formats for any objects this endpoint will provide (here, ris only)
	// id param only: formats for this object (also ris only)
	// in these cases, response will be the same (modulo an id attribute, and http status)

	if format == "" {
		// format was not set; return list of supported formats:
		// * if id was NOT set, list supported formats for any item this endpoint could handle
		// * if id was set, list supported formats for this item specifically
		//
		// notes:
		// * the list of supported formats is the same in all cases: just ris
		// * the presence of an id adds an id attribute to the response, and affects http status

		// build xml response via marshaling to guard against script injection
		type unapiFormat struct {
			Name string `xml:"name,attr"`
			Type string `xml:"type,attr"`
		}

		type unapiFormats struct {
			XMLName xml.Name      `xml:"formats"`
			ID      string        `xml:"id,attr,omitempty"`
			Formats []unapiFormat `xml:"format"`
		}

		data := unapiFormats{
			ID: id,
			Formats: []unapiFormat{
				{
					Name: "ris",
					Type: p.config.Formats.RIS.ContentType,
				},
			},
		}

		output, err := xml.Marshal(data)
		if err != nil {
			c.String(http.StatusInternalServerError, err.Error())
			return
		}

		// go xml does not support self-closing tags, which are used in the unAPI spec, and
		// therefore may be expected by consumers.  as a workaround, use regex to close the
		// format tag which is the only tag used here that can (and will) be empty.
		re := regexp.MustCompile(`<(format)([^>]*?)></format>`)
		selfClosed := re.ReplaceAll(output, []byte("<$1$2 />"))

		// build final response: "<?xml" ... header, plus unAPI response
		res := xml.Header + string(selfClosed)

		status := http.StatusOK
		if id != "" {
			status = http.StatusMultipleChoices
		}

		c.Header("Content-Type", "application/xml")
		c.String(status, res)

		return
	}

	if id == "" {
		// format was set, but id was not
		c.String(http.StatusBadRequest, "missing id")
		return
	}

	// handle supported formats
	switch format {
	case "ris":
		cl := clientContext{}
		cl.init(p, c)

		p.citationHandler(&cl, false, []citationType{newRisEncoder(p.config.Formats.RIS)})

		return
	}

	// format is not supported for this (or any) id
	c.String(http.StatusNotAcceptable, "unhandled format")
}

func (p *serviceContext) ignoreHandler(c *gin.Context) {
}

func (p *serviceContext) versionHandler(c *gin.Context) {
	cl := clientContext{}
	cl.init(p, c)

	c.JSON(http.StatusOK, p.version)
}

func (p *serviceContext) healthCheckHandler(c *gin.Context) {
	cl := clientContext{}
	cl.init(p, c)

	s := citationsContext{}
	s.init(p, &cl)

	if s.client.opts.verbose == false {
		s.client.nolog = true
	}

	// build response

	type hcResp struct {
		Healthy bool   `json:"healthy"`
		Message string `json:"message,omitempty"`
	}

	hcMap := make(map[string]hcResp)

	hcMap["self"] = hcResp{Healthy: true}

	c.JSON(http.StatusOK, hcMap)
}

func (s *citationsContext) getContents(citation citationType) (string, error) {
	data, err := citation.Contents()

	if err != nil {
		return "", err
	}

	// extra formatting/sanitizing could go here

	return data, nil
}

func (s *citationsContext) serveSingleCitation(citation citationType) {
	c := s.client.ginCtx

	data, err := s.getContents(citation)

	if err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}

	fileName := citation.FileName()
	contentType := citation.ContentType()

	if s.client.opts.inline == true || fileName == "" {
		c.Header("Content-Type", contentType)
		c.String(http.StatusOK, data)
		return
	}

	reader := strings.NewReader(data)
	contentLength := int64(len(data))

	extraHeaders := map[string]string{
		"Content-Disposition": mime.FormatMediaType("attachment", map[string]string{"filename": fileName}),
	}

	c.DataFromReader(http.StatusOK, contentLength, contentType, reader, extraHeaders)
}

func (s *citationsContext) serveMultipleCitations(citations []citationType) {
	c := s.client.ginCtx

	// build json of multi-formats

	type citationResp struct {
		Label string `json:"label"`
		Value string `json:"value"`
	}

	resp := []citationResp{}

	for _, citation := range citations {
		data, err := s.getContents(citation)

		if err != nil {
			s.log("WARNING: failed to generate %s citation: %s", citation.Label(), err.Error())
			continue
		}

		resp = append(resp, citationResp{Label: citation.Label(), Value: data})
	}

	c.JSON(http.StatusOK, resp)
}
