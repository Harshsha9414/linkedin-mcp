package voyager

// This file turns LinkedIn's "normalized JSON" responses (a flat pool of
// entities cross-referenced by URN) into clean, agent-friendly structures.
// Every parser falls back to including the raw payload when it can't find the
// expected shapes, because these undocumented schemas drift over time.

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

type entity = map[string]any

// normalizedDoc is a parsed normalized+json payload.
type normalizedDoc struct {
	Raw      any
	Included []entity
	byURN    map[string]entity
}

func parseNormalized(raw []byte) (*normalizedDoc, error) {
	var full any
	if err := json.Unmarshal(raw, &full); err != nil {
		return nil, err
	}
	d := &normalizedDoc{Raw: full, byURN: map[string]entity{}}
	if m, ok := full.(map[string]any); ok {
		if inc, ok := m["included"].([]any); ok {
			for _, e := range inc {
				if em, ok := e.(entity); ok {
					d.Included = append(d.Included, em)
					if urn, ok := em["entityUrn"].(string); ok {
						d.byURN[urn] = em
					}
				}
			}
		}
	}
	return d, nil
}

// byTypeSuffix returns entities whose $type ends with suffix
// (exact section match: ".Profile" does not match "...ProfileView").
func (d *normalizedDoc) byTypeSuffix(suffix string) []entity {
	var out []entity
	for _, e := range d.Included {
		if t, ok := e["$type"].(string); ok && strings.HasSuffix(t, suffix) {
			out = append(out, e)
		}
	}
	return out
}

// byTypeContains matches $type substrings (for family-level filtering).
func (d *normalizedDoc) byTypeContains(substr string) []entity {
	var out []entity
	for _, e := range d.Included {
		if t, ok := e["$type"].(string); ok && strings.Contains(t, substr) {
			out = append(out, e)
		}
	}
	return out
}

// resolve follows a "*urn" or plain-URN reference into included[].
func (d *normalizedDoc) resolve(ref any) (entity, bool) {
	s, ok := ref.(string)
	if !ok {
		return nil, false
	}
	s = strings.TrimPrefix(s, "*")
	e, ok := d.byURN[s]
	return e, ok
}

// getStr returns the first present string among the keys.
func getStr(m entity, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k].(string); ok && v != "" {
			return v
		}
	}
	return ""
}

// refText resolves a value that may be plain text, a reference to a text
// entity, or a nested text object ("commentary"/"content"/"value").
func refText(d *normalizedDoc, v any, depth int) string {
	if depth > 6 || v == nil {
		return ""
	}
	switch t := v.(type) {
	case string:
		if strings.HasPrefix(t, "*") || strings.HasPrefix(t, "urn:") {
			if e, ok := d.resolve(t); ok {
				return refText(d, e, depth+1)
			}
			return ""
		}
		return t
	case map[string]any:
		if s, ok := t["text"].(string); ok && s != "" {
			return s
		}
		for _, k := range []string{"commentary", "*commentary", "content", "*content", "value", "message", "headline", "*headline"} {
			if raw, ok := t[k]; ok {
				if s := refText(d, raw, depth+1); s != "" {
					return s
				}
			}
		}
	}
	return ""
}

// dateRange extracts a human date like "Mar 2021" / "2021" / "Present".
func (d *normalizedDoc) dateRange(m entity, key string) (start, end string) {
	var r any
	if v, ok := m[key]; ok {
		r = v
	} else if v, ok := m["*"+key]; ok {
		r = v
	} else {
		return "", ""
	}
	if s, ok := r.(string); ok {
		if e, ok2 := d.resolve(s); ok2 {
			r = e
		} else {
			return "", ""
		}
	}
	rm, ok := r.(entity)
	if !ok {
		return "", ""
	}
	get := func(k string) (int, int) {
		var v any = rm[k]
		if s, ok := v.(string); ok {
			if e, ok2 := d.resolve(s); ok2 {
				v = e
			} else {
				return 0, 0
			}
		}
		em, ok := v.(entity)
		if !ok {
			return 0, 0
		}
		y, _ := em["year"].(float64)
		mm, _ := em["month"].(float64)
		return int(y), int(mm)
	}
	sy, sm := get("start")
	ey, em := get("end")
	return fmtDate(sy, sm), fmtDate(ey, em)
}

func fmtDate(year, month int) string {
	if year == 0 {
		return ""
	}
	if month < 1 || month > 12 {
		return fmt.Sprintf("%d", year)
	}
	return time.Month(month).String()[:3] + " " + fmt.Sprintf("%d", year)
}

// deepCollect finds the first value for each wanted key anywhere in the tree.
func deepCollect(v any, keys []string, out map[string]any, depth int) {
	if depth > 14 || len(out) == len(keys) {
		return
	}
	switch t := v.(type) {
	case map[string]any:
		for k, sub := range t {
			clean := strings.TrimPrefix(k, "*")
			for _, want := range keys {
				if strings.EqualFold(clean, want) {
					if _, exists := out[want]; !exists {
						switch sv := sub.(type) {
						case float64, string:
							out[want] = sv
						}
					}
				}
			}
			deepCollect(sub, keys, out, depth+1)
		}
	case []any:
		for _, sub := range t {
			deepCollect(sub, keys, out, depth+1)
		}
	}
}

func msToTime(v any) string {
	if f, ok := v.(float64); ok {
		return time.UnixMilli(int64(f)).UTC().Format("2006-01-02 15:04")
	}
	return ""
}

// ParseProfileJSON converts a get_my_profile raw payload into a clean map.
func ParseProfileJSON(raw []byte) map[string]any {
	d, err := parseNormalized(raw)
	if err != nil {
		return nil
	}
	profiles := d.byTypeSuffix(".Profile")
	if len(profiles) == 0 {
		profiles = d.byTypeContains("identity.profile.Profile")
	}
	if len(profiles) == 0 {
		return nil
	}
	// Pick the richest candidate as the main profile.
	main := profiles[0]
	for _, p := range profiles {
		if len(p) > len(main) {
			main = p
		}
	}
	out := map[string]any{}
	if name := getStr(main, "fullName", "name"); name != "" {
		out["name"] = name
	} else if fn, ln := getStr(main, "firstName"), getStr(main, "lastName"); fn != "" || ln != "" {
		out["name"] = strings.TrimSpace(fn + " " + ln)
	}
	if h := getStr(main, "headline"); h != "" {
		out["headline"] = h
	}
	if s := refText(d, main["summary"], 0); s != "" {
		out["about"] = s
	}
	if s := getStr(main, "locationName", "location"); s != "" {
		out["location"] = s
	}
	if pub := getStr(main, "publicIdentifier"); pub != "" {
		out["public_id"] = pub
		out["profile_url"] = "https://www.linkedin.com/in/" + pub + "/"
	}

	experience := []any{}
	for _, e := range d.byTypeSuffix(".ProfilePosition") {
		company := getStr(e, "companyName")
		if company == "" {
			if ce, ok := d.resolve(e["*company"]); ok {
				company = getStr(ce, "companyName", "name", "universalName")
			}
		}
		start, end := d.dateRange(e, "dateRange")
		current := false
		if b, ok := e["isCurrent"].(bool); ok {
			current = b
		}
		if current {
			end = "Present"
		}
		item := map[string]any{"urn": getStr(e, "entityUrn")}
		if v := getStr(e, "title"); v != "" {
			item["title"] = v
		}
		if v := company; v != "" {
			item["company"] = v
		}
		if v := getStr(e, "locationName", "location"); v != "" {
			item["location"] = v
		}
		if v := getStr(e, "description"); v != "" {
			item["description"] = v
		}
		if v := start; v != "" {
			item["start"] = v
		}
		if v := end; v != "" {
			item["end"] = v
		}
		experience = append(experience, item)
	}
	if len(experience) > 0 {
		out["experience"] = experience
	}

	education := []any{}
	for _, e := range d.byTypeSuffix(".ProfileEducation") {
		start, end := d.dateRange(e, "dateRange")
		item := map[string]any{"urn": getStr(e, "entityUrn")}
		if v := getStr(e, "schoolName"); v != "" {
			item["school"] = v
		}
		if v := getStr(e, "degreeName"); v != "" {
			item["degree"] = v
		}
		if v := getStr(e, "fieldOfStudyName", "fieldOfStudy"); v != "" {
			item["field"] = v
		}
		if v := getStr(e, "grade"); v != "" {
			item["grade"] = v
		}
		if v := start; v != "" {
			item["start"] = v
		}
		if v := end; v != "" {
			item["end"] = v
		}
		education = append(education, item)
	}
	if len(education) > 0 {
		out["education"] = education
	}

	projects := []any{}
	for _, e := range d.byTypeSuffix(".ProfileProject") {
		start, end := d.dateRange(e, "dateRange")
		item := map[string]any{"urn": getStr(e, "entityUrn")}
		if v := getStr(e, "name"); v != "" {
			item["name"] = v
		}
		if v := getStr(e, "description"); v != "" {
			item["description"] = v
		}
		if v := getStr(e, "url"); v != "" {
			item["url"] = v
		}
		if v := start; v != "" {
			item["start"] = v
		}
		if v := end; v != "" {
			item["end"] = v
		}
		projects = append(projects, item)
	}
	if len(projects) > 0 {
		out["projects"] = projects
	}

	certs := []any{}
	for _, e := range d.byTypeSuffix(".ProfileCertification") {
		start, end := d.dateRange(e, "dateRange")
		item := map[string]any{"urn": getStr(e, "entityUrn")}
		if v := getStr(e, "name"); v != "" {
			item["name"] = v
		}
		if v := getStr(e, "authority"); v != "" {
			item["authority"] = v
		}
		if v := getStr(e, "licenseNumber"); v != "" {
			item["license_number"] = v
		}
		if v := getStr(e, "url"); v != "" {
			item["url"] = v
		}
		if v := start; v != "" {
			item["issued"] = v
		}
		if v := end; v != "" {
			item["expires"] = v
		}
		certs = append(certs, item)
	}
	if len(certs) > 0 {
		out["certifications"] = certs
	}

	skills := []any{}
	for _, e := range d.byTypeSuffix(".ProfileSkill") {
		name := getStr(e, "name")
		if name == "" {
			if se, ok := d.resolve(e["*skill"]); ok {
				name = getStr(se, "name")
			}
		}
		if name != "" {
			skills = append(skills, map[string]any{"urn": getStr(e, "entityUrn"), "name": name})
		}
	}
	if len(skills) > 0 {
		out["skills"] = skills
	}

	return out
}

// ParseFeedJSON converts raw feed updates into a clean list of posts.
func ParseFeedJSON(raw []byte) map[string]any {
	d, err := parseNormalized(raw)
	if err != nil {
		return nil
	}
	updates := d.byTypeContains("feed.Update")
	if len(updates) == 0 {
		return nil
	}
	items := []any{}
	seen := map[string]bool{}
	for _, u := range updates {
		urn := getStr(u, "objectUrn", "urn", "entityUrn")
		if urn == "" || seen[urn] {
			continue
		}
		seen[urn] = true
		item := map[string]any{"urn": urn}

		if ae, ok := d.resolve(u["*actor"]); ok {
			author := map[string]any{}
			if fn, ln := getStr(ae, "firstName"), getStr(ae, "lastName"); fn != "" || ln != "" {
				author["name"] = strings.TrimSpace(fn + " " + ln)
			}
			if v := getStr(ae, "headline"); v != "" {
				author["headline"] = v
			}
			if v := getStr(ae, "publicIdentifier"); v != "" {
				author["public_id"] = v
			}
			if len(author) > 0 {
				item["author"] = author
			}
		}
		text := ""
		if ce, ok := d.resolve(u["*updateContent"]); ok {
			text = refText(d, ce, 0)
		}
		if text == "" {
			text = refText(d, u["*commentary"], 0)
		}
		if text != "" {
			item["text"] = text
		}
		if ts := msToTime(u["createdAt"]); ts != "" {
			item["posted_at"] = ts
		}
		items = append(items, item)
	}
	if len(items) == 0 {
		return nil
	}
	return map[string]any{"updates": items}
}

// ParseCommentsJSON converts a raw comments payload into a clean list.
func ParseCommentsJSON(raw []byte) map[string]any {
	d, err := parseNormalized(raw)
	if err != nil {
		return nil
	}
	var comments []entity
	comments = append(comments, d.byTypeSuffix("CommentsComment")...)
	comments = append(comments, d.byTypeSuffix("social.Comment")...)
	if len(comments) == 0 {
		return nil
	}
	items := []any{}
	seen := map[string]bool{}
	for _, c := range comments {
		urn := getStr(c, "entityUrn")
		if urn == "" || seen[urn] {
			continue
		}
		seen[urn] = true
		item := map[string]any{"urn": urn}
		if ae, ok := d.resolve(c["*actor"]); ok {
			if fn, ln := getStr(ae, "firstName"), getStr(ae, "lastName"); fn != "" || ln != "" {
				item["author"] = strings.TrimSpace(fn + " " + ln)
			} else if n := getStr(ae, "name"); n != "" {
				item["author"] = n
			}
		}
		text := refText(d, c, 0)
		if text != "" {
			item["text"] = text
		}
		if ts := msToTime(c["created"]); ts != "" {
			item["created"] = ts
		}
		items = append(items, item)
	}
	if len(items) == 0 {
		return nil
	}
	return map[string]any{"comments": items}
}

// ParseNotificationsJSON converts a raw notifications payload into a clean list.
func ParseNotificationsJSON(raw []byte) map[string]any {
	d, err := parseNormalized(raw)
	if err != nil {
		return nil
	}
	notes := d.byTypeContains("notifications")
	if len(notes) == 0 {
		return nil
	}
	items := []any{}
	seen := map[string]bool{}
	for _, n := range notes {
		urn := getStr(n, "entityUrn", "objectUrn")
		if urn == "" || seen[urn] {
			continue
		}
		seen[urn] = true
		item := map[string]any{"urn": urn}
		if v := getStr(n, "notificationType"); v != "" {
			item["type"] = v
		}
		if ae, ok := d.resolve(n["*actor"]); ok {
			if fn, ln := getStr(ae, "firstName"), getStr(ae, "lastName"); fn != "" || ln != "" {
				item["actor"] = strings.TrimSpace(fn + " " + ln)
			}
		}
		if text := refText(d, n["headline"], 0); text != "" {
			item["headline"] = text
		}
		if ts := msToTime(n["created"]); ts != "" {
			item["at"] = ts
		}
		items = append(items, item)
	}
	if len(items) == 0 {
		return nil
	}
	return map[string]any{"notifications": items}
}

// ParseStatsJSON extracts engagement counters from any raw social payload.
func ParseStatsJSON(raw []byte) map[string]any {
	var full any
	if err := json.Unmarshal(raw, &full); err != nil {
		return nil
	}
	out := map[string]any{}
	deepCollect(full, []string{
		"totalLikes", "totalComments", "totalImpressions", "impressions",
		"shares", "reposts", "reactionSummaries", "numLikes",
	}, out, 0)
	return out
}
