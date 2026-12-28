package multisite_object_lock_sync_test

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
// it is enabled, and its default retention rule, if any. Two XML documents
// that differ in formatting only are the same lockConfig.
type lockConfig struct {
	Enabled bool
	Mode    string
	Days    int
	Years   int
}

func (c lockConfig) String() string {
	return fmt.Sprintf("enabled=%t mode=%q days=%d years=%d", c.Enabled, c.Mode, c.Days, c.Years)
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

// lockAbsent is the S3 error code of GET ?object-lock on a bucket that has
// no object lock configuration.
const lockAbsent = "ObjectLockConfigurationNotFoundError"

// lockRead is one GET ?object-lock of a bucket in a zone: the answer, or the
// way the request ended without one.
type lockRead struct {
	Zone, Bucket string
	Err          string
	Status       int
	Code         string
	// Config is the parsed body of a 200; Unparsed is why it is not.
	Config   lockConfig
	Unparsed string
	// Raw is the response body as received, cut to lockRawBound bytes.
	Raw string
}

func observeLockRead(zone, bucket string, status int, body []byte, err error) lockRead {
	read := lockRead{Zone: zone, Bucket: bucket}
	if err != nil {
		read.Err = err.Error()
		return read
	}
	read.Status, read.Code, read.Raw = status, harness.S3ErrorCode(body), rawBody(body)
	if status == http.StatusOK {
		if read.Config, err = parseLockConfig(body); err != nil {
			read.Unparsed = err.Error()
		}
	}
	return read
}

// lockRawBound bounds the response body kept as evidence. A configuration
// of the case is about 250 bytes.
const lockRawBound = 1024

// rawBody is the body as evidence: bounded, on one line.
func rawBody(body []byte) string {
	cut := ""
	if len(body) > lockRawBound {
		body, cut = body[:lockRawBound], fmt.Sprintf(" (cut, %d bytes in all)", len(body))
	}
	return fmt.Sprintf("%q%s", body, cut)
}

// parseVersioning reads the Status of a GET ?versioning body. A bucket that
// never had versioning answers a configuration without a Status, which is
// returned as "".
func parseVersioning(body []byte) (string, error) {
	var doc struct {
		XMLName xml.Name `xml:"VersioningConfiguration"`
		Status  string   `xml:"Status"`
	}
	if err := xml.Unmarshal(body, &doc); err != nil {
		return "", err
	}
	return doc.Status, nil
}

// checkVersioning checks the read-back of the versioning state of the
// bucket made with object lock, in the zone it was made in. Object lock
// requires versioning; a bucket that reports object lock without it is not
// the prerequisite the case compares zones for.
func checkVersioning(status int, body []byte, err error) error {
	if err != nil || status != http.StatusOK {
		return fmt.Errorf("condition not established: the source zone does not answer the versioning of the bucket made with object lock: status=%d error=%v", status, err)
	}
	state, err := parseVersioning(body)
	if err != nil || state != "Enabled" {
		return fmt.Errorf("condition not established: the bucket made with object lock does not have versioning enabled in the source zone: status %q, body %s (%v)", state, rawBody(body), err)
	}
	return nil
}

func (r lockRead) String() string {
	switch {
	case r.Err != "":
		return fmt.Sprintf("zone %s bucket %s: request failed: %s", r.Zone, r.Bucket, r.Err)
	case r.Status != http.StatusOK:
		return fmt.Sprintf("zone %s bucket %s: status=%d code=%q", r.Zone, r.Bucket, r.Status, r.Code)
	case r.Unparsed != "":
		return fmt.Sprintf("zone %s bucket %s: status=200, body not a configuration: %s", r.Zone, r.Bucket, r.Unparsed)
	}
	return fmt.Sprintf("zone %s bucket %s: status=200 %s", r.Zone, r.Bucket, r.Config)
}

// has reports whether the read answered exactly the configuration.
func (r lockRead) has(want lockConfig) bool {
	return r.Err == "" && r.Status == http.StatusOK && r.Unparsed == "" && r.Config == want
}

// absent reports whether the read answered that the bucket has no object
// lock configuration.
func (r lockRead) absent() bool {
	return r.Err == "" && r.Status == http.StatusNotFound && r.Code == lockAbsent
}

// checkSource checks the read-back of the configuration in the zone it was
// applied in. Nothing can be said about its propagation unless the source
// itself answers it.
func checkSource(read lockRead, want lockConfig) error {
	if !read.has(want) {
		return fmt.Errorf("condition not established: the source zone does not read back the configuration it accepted (%s): %s", want, read)
	}
	return nil
}

// checkUnlocked checks a read of the control bucket, which was created
// without object lock: every zone must answer that it has no configuration.
func checkUnlocked(read lockRead) error {
	if !read.absent() {
		return fmt.Errorf("control failed: a bucket created without object lock does not answer 404 %s: %s", lockAbsent, read)
	}
	return nil
}

// lockRule is a configuration that the source zone gets in one step.
type lockRule struct {
	Step   string
	Config lockConfig
}

// judgeRules judges the last read of each rule in the other zone, in the order
// in which the rules were applied. A rule that did not arrive ends the
// comparison, so only the last read may show a symptom; without one every rule
// must have been applied.
func judgeRules(rules []lockRule, arrivals []lockRead) ([]string, error) {
	if len(arrivals) == 0 || len(arrivals) > len(rules) {
		return nil, fmt.Errorf("outcome not observed: %d reads for %d rules", len(arrivals), len(rules))
	}
	for i, read := range arrivals {
		symptoms, err := judgeDestination(read, rules[i].Config)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", rules[i].Step, err)
		}
		if len(symptoms) == 0 {
			continue
		}
		if i != len(arrivals)-1 {
			return nil, fmt.Errorf("outcome not observed: a rule was applied after the %s one had not arrived", rules[i].Step)
		}
		return symptoms, nil
	}
	if len(arrivals) != len(rules) {
		return nil, fmt.Errorf("outcome not observed: %d of %d rules were applied", len(arrivals), len(rules))
	}
	return nil, nil
}

// judgeDestination judges the last read of the configuration in the other
// zone after the metadata checkpoint. Only an answer about the configuration
// is the defect: none at all, or another one. A transport failure, a refusal
// or an unsupported operation says nothing about propagation.
func judgeDestination(read lockRead, want lockConfig) ([]string, error) {
	switch {
	case read.has(want):
		return nil, nil
	case read.absent():
		return []string{fmt.Sprintf("the destination zone has no object lock configuration for a bucket whose source has %s: %s", want, read)}, nil
	case read.Err == "" && read.Status == http.StatusOK && read.Unparsed == "":
		return []string{fmt.Sprintf("the destination zone answers another object lock configuration than the source's %s: %s", want, read)}, nil
	}
	return nil, fmt.Errorf("another fault: the destination zone did not answer the bucket's object lock configuration: %s", read)
}
