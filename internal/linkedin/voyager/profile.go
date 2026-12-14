package voyager

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
)

// sectionNames maps user-facing section names to Voyager collection names.
var sectionNames = map[string]string{
	"experience":     "positions",
	"education":      "educations",
	"project":        "projects",
	"certification":  "certifications",
	"skill":          "skills",
}

// dates builds a {"month": m, "year": y} map, omitting a zero month.
func dates(year, month int) map[string]any {
	if year == 0 {
		return nil
	}
	m := map[string]any{"year": year}
	if month > 0 {
		m["month"] = month
	}
	return m
}

// decorationVersions are ProfileView schema suffixes to probe. LinkedIn bumps
// the suffix when the schema changes; stale versions answer 400 while
// completely unknown paths bounce to the guest authwall (HTTP 999).
var decorationVersions = []int{96, 105, 15, 23, 33, 42, 46, 59, 66, 76, 82, 120, 130}

// GetProfile fetches the viewer's own full profile. Because these
// undocumented endpoints drift, several strategies are probed in order and the
// winner is cached for subsequent calls:
//
//  1. the cached path from a previous successful call
//  2. legacy identity/profiles/{slug}/profileView with version probing
//  3. dash finder: identity/dash/profiles?q=memberIdentity (slug / member URN)
//  4. dash GET-by-key with FullProfileWithEntities decoration probing
//
// On total failure the error lists which endpoints answered what, so the
// working decoration can be pinned from the agent's report.
func (c *Client) GetProfile(ctx context.Context) (string, error) {
	pub, err := c.PublicID(ctx)
	if err != nil {
		return "", err
	}
	mid, _ := c.MemberID(ctx)

	var attempts []string
	if c.profilePathCache != "" {
		attempts = append(attempts, c.profilePathCache)
	}
	for _, v := range decorationVersions {
		attempts = append(attempts, fmt.Sprintf(
			"identity/profiles/%s/profileView?decorationId=com.linkedin.voyager.dash.identity.profile.ProfileView-%d", pub, v))
	}
	identities := []string{pub}
	if mid != "" {
		identities = append(identities, "urn:li:member:"+mid, mid)
	}
	for _, id := range identities {
		attempts = append(attempts, "identity/dash/profiles?q=memberIdentity&memberIdentity="+url.QueryEscape(id))
	}
	if mid != "" {
		for _, v := range []int{96, 105, 15, 23} {
			attempts = append(attempts, fmt.Sprintf(
				"identity/dash/profiles/%s?decorationId=com.linkedin.voyager.dash.identity.profile.FullProfileWithEntities-%d", mid, v))
		}
	}

	var trace []string
	for _, path := range attempts {
		data, err := c.do(ctx, "GET", path, nil)
		if err == nil {
			c.profilePathCache = path // pin the working path
			return string(data), nil
		}
		msg := err.Error()
		if len(msg) > 110 {
			msg = msg[:110]
		}
		trace = append(trace, msg)
		if len(trace) > 6 {
			trace = trace[len(trace)-6:]
		}
	}
	return "", fmt.Errorf(
		"profile read failed after %d attempts (session itself is valid — /voyager/api/me works). "+
			"Likely endpoint/decoration drift; recent attempts: %s",
		len(attempts), strings.Join(trace, " | "))
}

// patchProfileField writes one profile field through whichever write endpoint
// generation the account is currently served, probing in order and caching
// the winner (same strategy as GetProfile). The legacy
// identity/profiles/{plainId}/profileViewUpdates route is dead — it bounces to
// the guest authwall (999) — so dash-generation routes keyed by the member URN
// are tried first.
func (c *Client) patchProfileField(ctx context.Context, field string, value any) error {
	body := map[string]any{
		"patch": map[string]any{"$set": map[string]any{field: value}},
	}
	mid, _ := c.MemberID(ctx)
	pid, _ := c.ProfileID(ctx)

	type cand struct{ path, kind string }
	var candidates []cand
	if c.profileWriteCache != "" {
		candidates = append(candidates, cand{c.profileWriteCache, "cached"})
	}
	if mid != "" {
		candidates = append(candidates,
			cand{"identity/dash/profiles/urn:li:fsd_profile:" + mid, "dash fsd_profile key"},
			cand{"identity/dash/profiles/urn:li:member:" + mid, "dash member key"},
		)
	}
	if pid != "" {
		candidates = append(candidates, cand{"identity/profiles/" + pid + "/profileViewUpdates", "legacy plainId profileViewUpdates"})
	}
	if mid != "" {
		candidates = append(candidates, cand{"identity/profiles/" + mid + "/profileViewUpdates", "legacy miniId profileViewUpdates"})
	}

	var trace []string
	for _, cd := range candidates {
		_, err := c.do(ctx, "PATCH", cd.path, body)
		if err == nil {
			c.profileWriteCache = cd.path
			return nil
		}
		msg := err.Error()
		if len(msg) > 110 {
			msg = msg[:110]
		}
		trace = append(trace, cd.kind+": "+msg)
		if len(trace) > 6 {
			trace = trace[len(trace)-6:]
		}
	}
	return fmt.Errorf("profile write (%s) failed after %d attempts; recent: %s", field, len(candidates), strings.Join(trace, " | "))
}

// UpdateHeadline sets the profile headline.
func (c *Client) UpdateHeadline(ctx context.Context, headline string) error {
	return c.patchProfileField(ctx, "headline", headline)
}

// UpdateAbout sets the "About" summary section.
func (c *Client) UpdateAbout(ctx context.Context, about string) error {
	return c.patchProfileField(ctx, "summary", about)
}

// Experience is one experience entry.
type Experience struct {
	Title       string
	Company     string
	CompanyURN  string
	Location    string
	Description string
	StartYear   int
	StartMonth  int
	EndYear     int
	EndMonth    int
	IsCurrent   bool
}

func (c *Client) positionsPath(ctx context.Context) (string, error) {
	pid, err := c.ProfileID(ctx)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("identity/profiles/%s/positions", pid), nil
}

func experiencePayload(e Experience) map[string]any {
	company := map[string]any{"companyName": e.Company}
	if e.CompanyURN != "" {
		company["urn"] = e.CompanyURN
		company["activeCompany"] = true
	}
	p := map[string]any{
		"title":       e.Title,
		"company":     company,
		"companyName": e.Company,
		"isCurrent":   e.IsCurrent,
	}
	if e.Location != "" {
		p["location"] = e.Location
	}
	if e.Description != "" {
		p["description"] = e.Description
	}
	if d := dates(e.StartYear, e.StartMonth); d != nil {
		p["startDate"] = d
	}
	if e.IsCurrent {
		p["activeEmployment"] = true
	} else if d := dates(e.EndYear, e.EndMonth); d != nil {
		p["endDate"] = d
	}
	return p
}

// AddExperience creates an experience entry.
func (c *Client) AddExperience(ctx context.Context, e Experience) (string, error) {
	path, err := c.positionsPath(ctx)
	if err != nil {
		return "", err
	}
	data, err := c.do(ctx, "POST", path, experiencePayload(e))
	if err != nil {
		return "", err
	}
	return extractCreatedURN(data), nil
}

// UpdateExperience patches an existing experience entry by URN; empty fields
// are left untouched.
func (c *Client) UpdateExperience(ctx context.Context, urn string, e Experience) error {
	path, err := c.positionsPath(ctx)
	if err != nil {
		return err
	}
	set := map[string]any{}
	if e.Title != "" {
		set["title"] = e.Title
	}
	if e.Company != "" {
		set["company"] = map[string]any{"companyName": e.Company}
		set["companyName"] = e.Company
	}
	if e.Location != "" {
		set["location"] = e.Location
	}
	if e.Description != "" {
		set["description"] = e.Description
	}
	if e.StartYear != 0 {
		set["startDate"] = dates(e.StartYear, e.StartMonth)
	}
	if e.EndYear != 0 {
		set["endDate"] = dates(e.EndYear, e.EndMonth)
	}
	if len(set) == 0 {
		return fmt.Errorf("no fields to update")
	}
	_, err = c.do(ctx, "PATCH", path+"/"+urlEncodeID(urn),
		map[string]any{"patch": map[string]any{"$set": set}})
	return err
}

// Education is one education entry.
type Education struct {
	School      string
	Degree      string
	Field       string
	Grade       string
	Activities  string
	Description string
	StartYear   int
	EndYear     int
}

func (c *Client) sectionPath(ctx context.Context, section string) (string, error) {
	name, ok := sectionNames[section]
	if !ok {
		return "", fmt.Errorf("unknown section %q (valid: %v)", section, keysOf(sectionNames))
	}
	pid, err := c.ProfileID(ctx)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("identity/profiles/%s/%s", pid, name), nil
}

func educationPayload(e Education) map[string]any {
	p := map[string]any{"schoolName": e.School}
	if e.Degree != "" {
		p["degreeName"] = e.Degree
	}
	if e.Field != "" {
		p["fieldOfStudyName"] = e.Field
	}
	if e.Grade != "" {
		p["grade"] = e.Grade
	}
	if e.Activities != "" {
		p["activities"] = e.Activities
	}
	if e.Description != "" {
		p["description"] = e.Description
	}
	if e.StartYear != 0 {
		p["startDate"] = map[string]any{"year": e.StartYear}
	}
	if e.EndYear != 0 {
		p["endDate"] = map[string]any{"year": e.EndYear}
	}
	return p
}

// AddEducation creates an education entry.
func (c *Client) AddEducation(ctx context.Context, e Education) (string, error) {
	path, err := c.sectionPath(ctx, "education")
	if err != nil {
		return "", err
	}
	data, err := c.do(ctx, "POST", path, educationPayload(e))
	if err != nil {
		return "", err
	}
	return extractCreatedURN(data), nil
}

// UpdateEducation patches an existing education entry by URN.
func (c *Client) UpdateEducation(ctx context.Context, urn string, e Education) error {
	path, err := c.sectionPath(ctx, "education")
	if err != nil {
		return err
	}
	set := map[string]any{}
	if e.School != "" {
		set["schoolName"] = e.School
	}
	if e.Degree != "" {
		set["degreeName"] = e.Degree
	}
	if e.Field != "" {
		set["fieldOfStudyName"] = e.Field
	}
	if e.Grade != "" {
		set["grade"] = e.Grade
	}
	if e.Activities != "" {
		set["activities"] = e.Activities
	}
	if e.Description != "" {
		set["description"] = e.Description
	}
	if e.StartYear != 0 {
		set["startDate"] = map[string]any{"year": e.StartYear}
	}
	if e.EndYear != 0 {
		set["endDate"] = map[string]any{"year": e.EndYear}
	}
	if len(set) == 0 {
		return fmt.Errorf("no fields to update")
	}
	_, err = c.do(ctx, "PATCH", path+"/"+urlEncodeID(urn),
		map[string]any{"patch": map[string]any{"$set": set}})
	return err
}

// Project is one project entry.
type Project struct {
	Name        string
	Description string
	URL         string
	StartYear   int
	StartMonth  int
	EndYear     int
	EndMonth    int
	IsCurrent   bool
}

func projectPayload(p Project) map[string]any {
	m := map[string]any{"name": p.Name}
	if p.Description != "" {
		m["description"] = p.Description
	}
	if p.URL != "" {
		m["url"] = p.URL
	}
	if d := dates(p.StartYear, p.StartMonth); d != nil {
		m["startDate"] = d
	}
	if p.IsCurrent {
		m["isCurrent"] = true
	} else if d := dates(p.EndYear, p.EndMonth); d != nil {
		m["endDate"] = d
	}
	return m
}

// AddProject creates a project entry.
func (c *Client) AddProject(ctx context.Context, p Project) (string, error) {
	path, err := c.sectionPath(ctx, "project")
	if err != nil {
		return "", err
	}
	data, err := c.do(ctx, "POST", path, projectPayload(p))
	if err != nil {
		return "", err
	}
	return extractCreatedURN(data), nil
}

// UpdateProject patches an existing project entry by URN.
func (c *Client) UpdateProject(ctx context.Context, urn string, p Project) error {
	path, err := c.sectionPath(ctx, "project")
	if err != nil {
		return err
	}
	set := map[string]any{}
	if p.Name != "" {
		set["name"] = p.Name
	}
	if p.Description != "" {
		set["description"] = p.Description
	}
	if p.URL != "" {
		set["url"] = p.URL
	}
	if p.StartYear != 0 {
		set["startDate"] = dates(p.StartYear, p.StartMonth)
	}
	if p.EndYear != 0 {
		set["endDate"] = dates(p.EndYear, p.EndMonth)
	}
	if len(set) == 0 {
		return fmt.Errorf("no fields to update")
	}
	_, err = c.do(ctx, "PATCH", path+"/"+urlEncodeID(urn),
		map[string]any{"patch": map[string]any{"$set": set}})
	return err
}

// Certification is one certification entry.
type Certification struct {
	Name          string
	Authority     string
	LicenseNumber string
	URL           string
	IssueYear     int
	IssueMonth    int
	ExpiryYear    int
	ExpiryMonth   int
	DoesNotExpire bool
}

func certificationPayload(ct Certification) map[string]any {
	m := map[string]any{"name": ct.Name}
	if ct.Authority != "" {
		m["authority"] = ct.Authority
	}
	if ct.LicenseNumber != "" {
		m["licenseNumber"] = ct.LicenseNumber
	}
	if ct.URL != "" {
		m["url"] = ct.URL
	}
	if d := dates(ct.IssueYear, ct.IssueMonth); d != nil {
		m["issueDate"] = d
	}
	if ct.DoesNotExpire {
		m["expires"] = false
	} else if d := dates(ct.ExpiryYear, ct.ExpiryMonth); d != nil {
		m["expiryDate"] = d
		m["expires"] = true
	}
	return m
}

// AddCertification creates a certification entry.
func (c *Client) AddCertification(ctx context.Context, ct Certification) (string, error) {
	path, err := c.sectionPath(ctx, "certification")
	if err != nil {
		return "", err
	}
	data, err := c.do(ctx, "POST", path, certificationPayload(ct))
	if err != nil {
		return "", err
	}
	return extractCreatedURN(data), nil
}

// UpdateCertification patches an existing certification entry by URN.
func (c *Client) UpdateCertification(ctx context.Context, urn string, ct Certification) error {
	path, err := c.sectionPath(ctx, "certification")
	if err != nil {
		return err
	}
	set := map[string]any{}
	if ct.Name != "" {
		set["name"] = ct.Name
	}
	if ct.Authority != "" {
		set["authority"] = ct.Authority
	}
	if ct.LicenseNumber != "" {
		set["licenseNumber"] = ct.LicenseNumber
	}
	if ct.URL != "" {
		set["url"] = ct.URL
	}
	if ct.IssueYear != 0 {
		set["issueDate"] = dates(ct.IssueYear, ct.IssueMonth)
	}
	if ct.ExpiryYear != 0 {
		set["expiryDate"] = dates(ct.ExpiryYear, ct.ExpiryMonth)
	}
	if len(set) == 0 {
		return fmt.Errorf("no fields to update")
	}
	_, err = c.do(ctx, "PATCH", path+"/"+urlEncodeID(urn),
		map[string]any{"patch": map[string]any{"$set": set}})
	return err
}

// AddSkill adds a skill to the profile.
func (c *Client) AddSkill(ctx context.Context, name string) (string, error) {
	path, err := c.sectionPath(ctx, "skill")
	if err != nil {
		return "", err
	}
	data, err := c.do(ctx, "POST", path, map[string]any{"name": name})
	if err != nil {
		return "", err
	}
	return extractCreatedURN(data), nil
}

// DeleteItem removes an entry from a section by URN.
func (c *Client) DeleteItem(ctx context.Context, section, urn string) error {
	path, err := c.sectionPath(ctx, section)
	if err != nil {
		return err
	}
	_, err = c.do(ctx, "DELETE", path+"/"+urlEncodeID(urn), nil)
	return err
}

// ---- helpers ----

// extractCreatedURN pulls the created entity URN from a Rest.li create
// response (body id, or header via caller).
func extractCreatedURN(data []byte) string {
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		return ""
	}
	if id, ok := m["id"].(string); ok {
		return id
	}
	if v, ok := m["value"].(map[string]any); ok {
		if id, ok := v["id"].(string); ok {
			return id
		}
	}
	return ""
}

func urlEncodeID(id string) string {
	id = strings.TrimPrefix(id, "urn:li:fsd_profilePosition:")
	id = strings.ReplaceAll(id, "(", "%28")
	id = strings.ReplaceAll(id, ")", "%29")
	return id
}

func keysOf(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
