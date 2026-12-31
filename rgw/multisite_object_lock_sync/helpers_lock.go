package multisite_object_lock_sync

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// lockConfig is the meaning of a bucket's object lock configuration: whether
// it is enabled, and its default retention, if any. Two XML documents that
// differ in formatting only are the same lockConfig.
type lockConfig struct {
	Enabled bool
	Mode    string
	Days    int
	Years   int
}

// document is the body of PUT ?object-lock for the configuration.
func (c lockConfig) document() []byte {
	period := fmt.Sprintf("<Days>%d</Days>", c.Days)
	if c.Years != 0 {
		period = fmt.Sprintf("<Years>%d</Years>", c.Years)
	}
	return []byte(`<ObjectLockConfiguration xmlns="http://s3.amazonaws.com/doc/2006-03-01/"><ObjectLockEnabled>Enabled</ObjectLockEnabled>` +
		`<Rule><DefaultRetention><Mode>` + c.Mode + `</Mode>` + period + `</DefaultRetention></Rule></ObjectLockConfiguration>`)
}

// lockRead is one GET ?object-lock of a bucket: the answer, or the way the
// request ended without one.
type lockRead struct {
	Err    string
	Status int
	Code   string
	// Config is the parsed body of a 200, and Unparsed the reason if it is no
	// configuration.
	Config   lockConfig
	Unparsed string
	// Raw is the start of the body.
	Raw string
}

func newLockRead(status int, body []byte, err error) lockRead {
	if err != nil {
		return lockRead{Err: err.Error()}
	}
	read := lockRead{Status: status, Code: harness.S3ErrorCode(body), Raw: fmt.Sprintf("%.1024s", body)}
	if status == http.StatusOK {
		if read.Config, err = parseLockConfig(body); err != nil {
			read.Unparsed = err.Error()
		}
	}
	return read
}

// isConfig reports whether the answer is a configuration, whichever it is.
func (r lockRead) isConfig() bool {
	return r.Err == "" && r.Status == http.StatusOK && r.Unparsed == ""
}

// has reports whether the answer is exactly this configuration.
func (r lockRead) has(want lockConfig) bool { return r.isConfig() && r.Config == want }

// absent reports whether the answer is that the bucket has no configuration. A
// failure, a refusal or a missing bucket says nothing about it.
func (r lockRead) absent() bool {
	return r.Err == "" && r.Status == http.StatusNotFound && r.Code == "ObjectLockConfigurationNotFoundError"
}

type lockElement struct {
	XMLName  xml.Name
	Text     string        `xml:",chardata"`
	Children []lockElement `xml:",any"`
}

func (e lockElement) fields(allowed ...string) (map[string]lockElement, error) {
	if strings.TrimSpace(e.Text) != "" {
		return nil, fmt.Errorf("unexpected text in %s", e.XMLName.Local)
	}
	fields := make(map[string]lockElement, len(e.Children))
	for _, child := range e.Children {
		name := child.XMLName.Local
		if child.XMLName.Space != e.XMLName.Space || !slices.Contains(allowed, name) {
			return nil, fmt.Errorf("unexpected element %v in %s", child.XMLName, e.XMLName.Local)
		}
		if _, duplicate := fields[name]; duplicate {
			return nil, fmt.Errorf("duplicate %s in %s", name, e.XMLName.Local)
		}
		fields[name] = child
	}
	return fields, nil
}

func (e lockElement) value() (string, error) {
	if len(e.Children) != 0 {
		return "", fmt.Errorf("%s contains nested elements", e.XMLName.Local)
	}
	return strings.TrimSpace(e.Text), nil
}

// parseLockConfig reads the native S3 layout of a successful GET ?object-lock.
// Unknown or ambiguous layouts cannot establish a missing retention rule.
func parseLockConfig(body []byte) (lockConfig, error) {
	const s3Namespace = "http://s3.amazonaws.com/doc/2006-03-01/"
	decoder := xml.NewDecoder(bytes.NewReader(body))
	var root lockElement
	if err := decoder.Decode(&root); err != nil {
		return lockConfig{}, err
	}
	if root.XMLName.Local != "ObjectLockConfiguration" || root.XMLName.Space != "" && root.XMLName.Space != s3Namespace {
		return lockConfig{}, fmt.Errorf("unexpected configuration root %v", root.XMLName)
	}
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return lockConfig{}, err
		}
		if _, comment := token.(xml.Comment); comment {
			continue
		}
		if raw, characterData := token.(xml.CharData); !characterData || strings.TrimSpace(string(raw)) != "" {
			return lockConfig{}, fmt.Errorf("unexpected content after ObjectLockConfiguration")
		}
	}
	fields, err := root.fields("ObjectLockEnabled", "Rule")
	if err != nil {
		return lockConfig{}, err
	}
	var config lockConfig
	if enabled, found := fields["ObjectLockEnabled"]; found {
		value, err := enabled.value()
		if err != nil {
			return lockConfig{}, err
		}
		if value != "Enabled" {
			return lockConfig{}, fmt.Errorf("ObjectLockEnabled is %q", value)
		}
		config.Enabled = true
	}
	rule, found := fields["Rule"]
	if !found {
		return config, nil
	}
	ruleFields, err := rule.fields("DefaultRetention")
	if err != nil {
		return lockConfig{}, err
	}
	retention, found := ruleFields["DefaultRetention"]
	if !found {
		return config, nil
	}
	if !config.Enabled {
		return lockConfig{}, fmt.Errorf("DefaultRetention requires ObjectLockEnabled")
	}
	fields, err = retention.fields("Mode", "Days", "Years")
	if err != nil {
		return lockConfig{}, err
	}
	config.Mode, err = fields["Mode"].value()
	if err != nil {
		return lockConfig{}, err
	}
	if config.Mode != "GOVERNANCE" && config.Mode != "COMPLIANCE" {
		return lockConfig{}, fmt.Errorf("DefaultRetention Mode is %q", config.Mode)
	}
	days, hasDays := fields["Days"]
	years, hasYears := fields["Years"]
	if hasDays == hasYears {
		return lockConfig{}, fmt.Errorf("DefaultRetention requires exactly one of Days or Years")
	}
	period := years
	if hasDays {
		period = days
	}
	value, err := period.value()
	if err != nil {
		return lockConfig{}, err
	}
	count, err := strconv.Atoi(value)
	if err != nil || count <= 0 {
		return lockConfig{}, fmt.Errorf("DefaultRetention %s is %q, want positive integer", period.XMLName.Local, value)
	}
	if hasDays {
		config.Days = count
	} else {
		config.Years = count
	}
	return config, nil
}
