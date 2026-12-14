package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"linkedinmcp/internal/linkedin/voyager"
)

// registerProfile adds profile read/edit tools (Voyager cookie session).
func registerProfile(s *mcp.Server, d *Deps) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "get_my_profile",
		Description: "Fetch the authenticated member's full LinkedIn profile — returned as clean structured JSON (name, headline, about, experience, education, projects, certifications, skills). Entry URNs here are needed for update/delete tools.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
		out, err := d.Voyager.GetProfile(ctx)
		if err != nil {
			return nil, nil, err
		}
		clean := voyager.ParseProfileJSON([]byte(out))
		if clean != nil {
			return jsonOut(clean)
		}
		return text(out) // unparseable schema drift: surface raw for debugging
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "update_headline",
		Description: "Set the member's profile headline (the short line shown under the name everywhere on LinkedIn).",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in struct {
		Headline string `json:"headline" jsonschema:"New headline text."`
	}) (*mcp.CallToolResult, any, error) {
		if err := d.RL.Wait(ctx, "profile"); err != nil {
			return nil, nil, err
		}
		if err := d.Voyager.UpdateHeadline(ctx, in.Headline); err != nil {
			return nil, nil, err
		}
		out := map[string]any{"updated": "headline", "value": in.Headline}
		// Verify by re-reading the profile.
		if raw, rerr := d.Voyager.GetProfile(ctx); rerr == nil {
			if p := voyager.ParseProfileJSON([]byte(raw)); p != nil {
				if h, _ := p["headline"].(string); h == in.Headline {
					out["verified"] = true
				} else {
					out["verified"] = false
					out["read_back"] = h
				}
			}
		}
		return jsonOut(out)
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "update_about",
		Description: "Set the member's profile 'About' (summary) section.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in struct {
		About string `json:"about" jsonschema:"New About text."`
	}) (*mcp.CallToolResult, any, error) {
		if err := d.RL.Wait(ctx, "profile"); err != nil {
			return nil, nil, err
		}
		if err := d.Voyager.UpdateAbout(ctx, in.About); err != nil {
			return nil, nil, err
		}
		out := map[string]any{"updated": "about"}
		if raw, rerr := d.Voyager.GetProfile(ctx); rerr == nil {
			if p := voyager.ParseProfileJSON([]byte(raw)); p != nil {
				if a, _ := p["about"].(string); a == in.About {
					out["verified"] = true
				}
			}
		}
		return jsonOut(out)
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "add_experience",
		Description: "Add an entry to the member's Experience section.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in struct {
		Title       string  `json:"title" jsonschema:"Job title."`
		Company     string  `json:"company" jsonschema:"Company name as displayed."`
		CompanyURN  *string `json:"company_urn,omitempty" jsonschema:"Optional company URN (urn:li:company:...) to link the company page."`
		Location    *string `json:"location,omitempty" jsonschema:"E.g. 'Bengaluru, India'."`
		Description *string `json:"description,omitempty" jsonschema:"Role description."`
		StartMonth  *int    `json:"start_month,omitempty" jsonschema:"1-12."`
		StartYear   *int    `json:"start_year,omitempty" jsonschema:"E.g. 2024."`
		EndMonth    *int    `json:"end_month,omitempty" jsonschema:"1-12; ignored when is_current is true."`
		EndYear     *int    `json:"end_year,omitempty" jsonschema:"Ignored when is_current is true."`
		IsCurrent   *bool   `json:"is_current,omitempty" jsonschema:"true for the current role."`
	}) (*mcp.CallToolResult, any, error) {
		e := voyager.Experience{
			Title:       in.Title,
			Company:     in.Company,
			CompanyURN:  str(in.CompanyURN),
			Location:    str(in.Location),
			Description: str(in.Description),
			StartMonth:  derefInt(in.StartMonth),
			StartYear:   derefInt(in.StartYear),
			EndMonth:    derefInt(in.EndMonth),
			EndYear:     derefInt(in.EndYear),
			IsCurrent:   derefBool(in.IsCurrent),
		}
		if e.IsCurrent {
			e.EndYear, e.EndMonth = 0, 0
		}
		if err := d.RL.Wait(ctx, "profile"); err != nil {
			return nil, nil, err
		}
		urn, err := d.Voyager.AddExperience(ctx, e)
		if err != nil {
			return nil, nil, err
		}
		return jsonOut(map[string]any{"created": urn})
	})

	type expIn struct {
		URN         string  `json:"urn" jsonschema:"URN of the experience entry from get_my_profile."`
		Title       *string `json:"title,omitempty"`
		Company     *string `json:"company,omitempty"`
		Location    *string `json:"location,omitempty"`
		Description *string `json:"description,omitempty"`
		StartMonth  *int    `json:"start_month,omitempty"`
		StartYear   *int    `json:"start_year,omitempty"`
		EndMonth    *int    `json:"end_month,omitempty"`
		EndYear     *int    `json:"end_year,omitempty"`
	}
	mcp.AddTool(s, &mcp.Tool{
		Name:        "update_experience",
		Description: "Patch an existing Experience entry by URN; only provided fields change.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in expIn) (*mcp.CallToolResult, any, error) {
		if err := d.RL.Wait(ctx, "profile"); err != nil {
			return nil, nil, err
		}
		e := voyager.Experience{
			Title:       str(in.Title),
			Company:     str(in.Company),
			Location:    str(in.Location),
			Description: str(in.Description),
			StartMonth:  derefInt(in.StartMonth),
			StartYear:   derefInt(in.StartYear),
			EndMonth:    derefInt(in.EndMonth),
			EndYear:     derefInt(in.EndYear),
		}
		if err := d.Voyager.UpdateExperience(ctx, in.URN, e); err != nil {
			return nil, nil, err
		}
		return jsonOut(map[string]any{"updated": in.URN})
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "add_education",
		Description: "Add an entry to the member's Education section.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in struct {
		School      string  `json:"school" jsonschema:"School name as displayed."`
		Degree      *string `json:"degree,omitempty" jsonschema:"E.g. 'B.Tech, Computer Science'."`
		Field       *string `json:"field,omitempty" jsonschema:"Field of study."`
		Grade       *string `json:"grade,omitempty"`
		Activities  *string `json:"activities,omitempty"`
		Description *string `json:"description,omitempty"`
		StartYear   *int    `json:"start_year,omitempty"`
		EndYear     *int    `json:"end_year,omitempty"`
	}) (*mcp.CallToolResult, any, error) {
		e := voyager.Education{
			School:      in.School,
			Degree:      str(in.Degree),
			Field:       str(in.Field),
			Grade:       str(in.Grade),
			Activities:  str(in.Activities),
			Description: str(in.Description),
			StartYear:   derefInt(in.StartYear),
			EndYear:     derefInt(in.EndYear),
		}
		if err := d.RL.Wait(ctx, "profile"); err != nil {
			return nil, nil, err
		}
		urn, err := d.Voyager.AddEducation(ctx, e)
		if err != nil {
			return nil, nil, err
		}
		return jsonOut(map[string]any{"created": urn})
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "update_education",
		Description: "Patch an existing Education entry by URN; only provided fields change.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in struct {
		URN         string  `json:"urn" jsonschema:"URN of the education entry from get_my_profile."`
		School      *string `json:"school,omitempty"`
		Degree      *string `json:"degree,omitempty"`
		Field       *string `json:"field,omitempty"`
		Grade       *string `json:"grade,omitempty"`
		Activities  *string `json:"activities,omitempty"`
		Description *string `json:"description,omitempty"`
		StartYear   *int    `json:"start_year,omitempty"`
		EndYear     *int    `json:"end_year,omitempty"`
	}) (*mcp.CallToolResult, any, error) {
		e := voyager.Education{
			School:      str(in.School),
			Degree:      str(in.Degree),
			Field:       str(in.Field),
			Grade:       str(in.Grade),
			Activities:  str(in.Activities),
			Description: str(in.Description),
			StartYear:   derefInt(in.StartYear),
			EndYear:     derefInt(in.EndYear),
		}
		if err := d.RL.Wait(ctx, "profile"); err != nil {
			return nil, nil, err
		}
		if err := d.Voyager.UpdateEducation(ctx, in.URN, e); err != nil {
			return nil, nil, err
		}
		return jsonOut(map[string]any{"updated": in.URN})
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "add_project",
		Description: "Add an entry to the member's Projects section.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in struct {
		Name        string  `json:"name" jsonschema:"Project name."`
		Description *string `json:"description,omitempty"`
		URL         *string `json:"url,omitempty"`
		StartMonth  *int    `json:"start_month,omitempty"`
		StartYear   *int    `json:"start_year,omitempty"`
		EndMonth    *int    `json:"end_month,omitempty"`
		EndYear     *int    `json:"end_year,omitempty"`
		IsCurrent   *bool   `json:"is_current,omitempty"`
	}) (*mcp.CallToolResult, any, error) {
		p := voyager.Project{
			Name:        in.Name,
			Description: str(in.Description),
			URL:         str(in.URL),
			StartMonth:  derefInt(in.StartMonth),
			StartYear:   derefInt(in.StartYear),
			EndMonth:    derefInt(in.EndMonth),
			EndYear:     derefInt(in.EndYear),
			IsCurrent:   derefBool(in.IsCurrent),
		}
		if p.IsCurrent {
			p.EndYear, p.EndMonth = 0, 0
		}
		if err := d.RL.Wait(ctx, "profile"); err != nil {
			return nil, nil, err
		}
		urn, err := d.Voyager.AddProject(ctx, p)
		if err != nil {
			return nil, nil, err
		}
		return jsonOut(map[string]any{"created": urn})
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "update_project",
		Description: "Patch an existing Project entry by URN; only provided fields change.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in struct {
		URN         string  `json:"urn" jsonschema:"URN of the project entry from get_my_profile."`
		Name        *string `json:"name,omitempty"`
		Description *string `json:"description,omitempty"`
		URL         *string `json:"url,omitempty"`
		StartMonth  *int    `json:"start_month,omitempty"`
		StartYear   *int    `json:"start_year,omitempty"`
		EndMonth    *int    `json:"end_month,omitempty"`
		EndYear     *int    `json:"end_year,omitempty"`
	}) (*mcp.CallToolResult, any, error) {
		p := voyager.Project{
			Name:        str(in.Name),
			Description: str(in.Description),
			URL:         str(in.URL),
			StartMonth:  derefInt(in.StartMonth),
			StartYear:   derefInt(in.StartYear),
			EndMonth:    derefInt(in.EndMonth),
			EndYear:     derefInt(in.EndYear),
		}
		if err := d.RL.Wait(ctx, "profile"); err != nil {
			return nil, nil, err
		}
		if err := d.Voyager.UpdateProject(ctx, in.URN, p); err != nil {
			return nil, nil, err
		}
		return jsonOut(map[string]any{"updated": in.URN})
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "add_certification",
		Description: "Add an entry to the member's Licenses & Certifications section.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in struct {
		Name          string  `json:"name" jsonschema:"Certification name."`
		Authority     *string `json:"authority,omitempty" jsonschema:"Issuing organization."`
		LicenseNumber *string `json:"license_number,omitempty"`
		URL           *string `json:"url,omitempty"`
		IssueMonth    *int    `json:"issue_month,omitempty"`
		IssueYear     *int    `json:"issue_year,omitempty"`
		ExpiryMonth   *int    `json:"expiry_month,omitempty"`
		ExpiryYear    *int    `json:"expiry_year,omitempty"`
		DoesNotExpire *bool   `json:"does_not_expire,omitempty"`
	}) (*mcp.CallToolResult, any, error) {
		ct := voyager.Certification{
			Name:          in.Name,
			Authority:     str(in.Authority),
			LicenseNumber: str(in.LicenseNumber),
			URL:           str(in.URL),
			IssueMonth:    derefInt(in.IssueMonth),
			IssueYear:     derefInt(in.IssueYear),
			ExpiryMonth:   derefInt(in.ExpiryMonth),
			ExpiryYear:    derefInt(in.ExpiryYear),
			DoesNotExpire: derefBool(in.DoesNotExpire),
		}
		if err := d.RL.Wait(ctx, "profile"); err != nil {
			return nil, nil, err
		}
		urn, err := d.Voyager.AddCertification(ctx, ct)
		if err != nil {
			return nil, nil, err
		}
		return jsonOut(map[string]any{"created": urn})
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "update_certification",
		Description: "Patch an existing Certification entry by URN; only provided fields change.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in struct {
		URN           string  `json:"urn" jsonschema:"URN of the certification entry from get_my_profile."`
		Name          *string `json:"name,omitempty"`
		Authority     *string `json:"authority,omitempty"`
		LicenseNumber *string `json:"license_number,omitempty"`
		URL           *string `json:"url,omitempty"`
		IssueMonth    *int    `json:"issue_month,omitempty"`
		IssueYear     *int    `json:"issue_year,omitempty"`
		ExpiryMonth   *int    `json:"expiry_month,omitempty"`
		ExpiryYear    *int    `json:"expiry_year,omitempty"`
	}) (*mcp.CallToolResult, any, error) {
		ct := voyager.Certification{
			Name:          str(in.Name),
			Authority:     str(in.Authority),
			LicenseNumber: str(in.LicenseNumber),
			URL:           str(in.URL),
			IssueMonth:    derefInt(in.IssueMonth),
			IssueYear:     derefInt(in.IssueYear),
			ExpiryMonth:   derefInt(in.ExpiryMonth),
			ExpiryYear:    derefInt(in.ExpiryYear),
		}
		if err := d.RL.Wait(ctx, "profile"); err != nil {
			return nil, nil, err
		}
		if err := d.Voyager.UpdateCertification(ctx, in.URN, ct); err != nil {
			return nil, nil, err
		}
		return jsonOut(map[string]any{"updated": in.URN})
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "add_skill",
		Description: "Add a skill to the member's Skills section.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in struct {
		Name string `json:"name" jsonschema:"Skill name, e.g. 'Go (Programming Language)'."`
	}) (*mcp.CallToolResult, any, error) {
		if err := d.RL.Wait(ctx, "profile"); err != nil {
			return nil, nil, err
		}
		urn, err := d.Voyager.AddSkill(ctx, in.Name)
		if err != nil {
			return nil, nil, err
		}
		return jsonOut(map[string]any{"created": urn})
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "delete_profile_item",
		Description: "Delete an entry from a profile section by URN. Section is one of: experience, education, project, certification, skill.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in struct {
		Section string `json:"section" jsonschema:"experience | education | project | certification | skill"`
		URN     string `json:"urn" jsonschema:"URN of the entry from get_my_profile."`
	}) (*mcp.CallToolResult, any, error) {
		if err := d.RL.Wait(ctx, "profile"); err != nil {
			return nil, nil, err
		}
		if err := d.Voyager.DeleteItem(ctx, in.Section, in.URN); err != nil {
			return nil, nil, err
		}
		return jsonOut(map[string]any{"deleted": in.URN, "section": in.Section})
	})
}
