package api

import (
	"encoding/xml"
	"fmt"
	"io/ioutil"
	"net/http"
	"strings"

	"github.com/happyreturns/fedex/models"
	"github.com/happyreturns/fedex/utils/redact"
	"github.com/sirupsen/logrus"
)

var (
	logger *logrus.Entry
)

func init() {
	logger = logrus.WithFields(logrus.Fields{
		"app": "fedex",
	})
}

// redact masks credentials and contact details in text that is about to be
// logged. Request and response bodies must never be logged without it.
func (a API) redact(s string) string {
	return redact.Values(redact.XML(s), a.Key, a.Password, a.Account, a.Meter)
}

func (a API) makeRequestAndUnmarshalResponse(url string, request *models.Envelope, response models.Response) error {
	// Create request body
	reqXML, err := xml.Marshal(request)
	if err != nil {
		return fmt.Errorf("marshal request xml: %s", err)
	}

	// Post XML
	content, err := postXML(a.FedExURL+url, string(reqXML), a.HttpClient)
	if err != nil {
		logger.WithFields(logrus.Fields{
			"url":     url,
			"request": a.redact(string(reqXML)),
			"err":     a.redact(err.Error()),
		}).Error("error-posting-xml")
		return fmt.Errorf("post xml: %s", err)
	}

	// Parse response
	if err := xml.Unmarshal(content, response); err != nil {
		logger.WithFields(logrus.Fields{
			"url":      url,
			"request":  a.redact(string(reqXML)),
			"response": a.redact(string(content)),
			"err":      a.redact(err.Error()),
		}).Error("error-parsing-xml")
		return fmt.Errorf("parse xml: %s", err)
	}

	// Check if reply failed (FedEx responds with 200 even though it failed)
	if err := response.Error(); err != nil {
		// Frequently, an error is thrown because a tracking number could not be found.
		// This is business as usual for us, often we are looking up tracking numbers before
		// they are queriable on the shipping service.
		// In this case
		//   --> we DO NOT log an error, it is not an error from the logging perspective
		//   --> this is still considered an error from the code-level perspective,
		//       so we still return the error
		if !strings.Contains(err.Error(), "This tracking number cannot be found") {
			logger.WithFields(logrus.Fields{
				"url":      url,
				"request":  a.redact(string(reqXML)),
				"response": a.redact(string(content)),
				"err":      a.redact(err.Error()),
			}).Error("error-response")
		}

		// return the error, even if we didn't log it
		return fmt.Errorf("response error: %s", err)
	}

	return nil
}

// postXML to Fedex API and return response
func postXML(url, xml string, httpClient *http.Client) ([]byte, error) {
	var resp *http.Response
	var err error
	if httpClient != nil {
		resp, err = httpClient.Post(url, "text/xml", strings.NewReader(xml))
	} else {
		resp, err = http.Post(url, "text/xml", strings.NewReader(xml))
	}

	if err != nil {
		return nil, err
	}

	defer resp.Body.Close()

	content, err := ioutil.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read all bytes: %s", err)
	}

	return content, nil
}
