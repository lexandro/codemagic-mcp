package codemagic

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// maxPageSize is the largest page the v3 API accepts.
const maxPageSize = 100

// BuildSummary is what list_builds and the polling path need, and nothing more.
type BuildSummary struct {
	ID           string
	AppID        string
	Status       string
	WorkflowID   string
	WorkflowName string
	Branch       string
	Tag          string
	Index        int
	CreatedAt    time.Time
	StartedAt    time.Time
	FinishedAt   time.Time
}

// Duration is the wall time the build ran for, or zero if it has not started or not finished.
func (b BuildSummary) Duration() time.Duration {
	if b.StartedAt.IsZero() || b.FinishedAt.IsZero() {
		return 0
	}
	return b.FinishedAt.Sub(b.StartedAt)
}

// Build adds the detail a diagnosis needs.
type Build struct {
	BuildSummary
	CommitHash            string
	CommitSubject         string
	CommitAuthor          string
	PullRequestNumber     int
	XcodeVersion          string
	FlutterVersion        string
	Platforms             []string
	AppStoreConnectStatus string
	Artifacts             []Artifact
}

// Artifact describes what a build produced. Content is never fetched.
type Artifact struct {
	Name        string
	SizeBytes   int64
	Type        string
	URL         string
	VersionName string
	VersionCode string
}

// BuildAction is one step of a build.
type BuildAction struct {
	ID         string
	Name       string
	Type       string
	Status     string
	StartedAt  time.Time
	FinishedAt time.Time
}

// BuildFilter narrows a build listing. appId, branch and tag are pushed upstream; the rest is
// applied here, because the legacy listing endpoint supports no other filter.
type BuildFilter struct {
	AppID      string
	WorkflowID string
	Branch     string
	Tag        string
	Status     string
}

// v1Build mirrors the legacy build listing item. The endpoint is undocumented, so every field
// is optional and a missing one simply yields a zero value.
type v1Build struct {
	ID             string `json:"_id"`
	AppID          string `json:"appId"`
	Status         string `json:"status"`
	WorkflowID     string `json:"workflowId"`
	FileWorkflowID string `json:"fileWorkflowId"`
	WorkflowName   string `json:"workflowName"`
	Branch         string `json:"branch"`
	Tag            string `json:"tag"`
	Index          int    `json:"index"`
	CreatedAt      string `json:"createdAt"`
	StartedAt      string `json:"startedAt"`
	FinishedAt     string `json:"finishedAt"`
}

func (b v1Build) toSummary() BuildSummary {
	workflowID := b.FileWorkflowID
	if workflowID == "" {
		workflowID = b.WorkflowID
	}
	return BuildSummary{
		ID:           b.ID,
		AppID:        b.AppID,
		Status:       b.Status,
		WorkflowID:   workflowID,
		WorkflowName: b.WorkflowName,
		Branch:       b.Branch,
		Tag:          b.Tag,
		Index:        b.Index,
		CreatedAt:    parseAPITime(b.CreatedAt),
		StartedAt:    parseAPITime(b.StartedAt),
		FinishedAt:   parseAPITime(b.FinishedAt),
	}
}

// ListBuilds returns recent builds, most recent first.
func (c *Client) ListBuilds(ctx context.Context, filter BuildFilter) ([]BuildSummary, error) {
	query := url.Values{}
	if filter.AppID != "" {
		query.Set("appId", filter.AppID)
	}
	if filter.Branch != "" {
		query.Set("branch", filter.Branch)
	}
	if filter.Tag != "" {
		query.Set("tag", filter.Tag)
	}

	result, err := c.do(ctx, request{
		method:     "GET",
		base:       c.baseURLV1,
		path:       "/builds",
		query:      query,
		idempotent: true,
	})
	if err != nil {
		return nil, err
	}

	var payload struct {
		Builds []v1Build `json:"builds"`
	}
	if err := json.Unmarshal(result.Body, &payload); err != nil {
		return nil, decodeError("build list", err)
	}

	builds := make([]BuildSummary, 0, len(payload.Builds))
	for _, raw := range payload.Builds {
		summary := raw.toSummary()
		if filter.WorkflowID != "" && summary.WorkflowID != filter.WorkflowID {
			continue
		}
		if filter.Status != "" && !strings.EqualFold(summary.Status, filter.Status) {
			continue
		}
		builds = append(builds, summary)
	}
	return builds, nil
}

// v3Build mirrors the documented v3 build schema — the typed source of truth for build detail.
type v3Build struct {
	ID       string `json:"id"`
	AppID    string `json:"app_id"`
	Status   string `json:"status"`
	Index    int    `json:"index"`
	Branch   string `json:"branch"`
	Tag      string `json:"tag"`
	Workflow struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"workflow"`
	Commit struct {
		Hash       string `json:"hash"`
		AuthorName string `json:"author_name"`
		Message    string `json:"message"`
	} `json:"commit"`
	PullRequest struct {
		Number int `json:"number"`
	} `json:"pull_request"`
	Config struct {
		XcodeVersion   string   `json:"xcode_version"`
		FlutterVersion string   `json:"flutter_version"`
		Platforms      []string `json:"platforms"`
	} `json:"config"`
	AppStoreConnectStatus string `json:"app_store_connect_status"`
	Artifacts             []struct {
		Name                  string `json:"name"`
		SizeInBytes           int64  `json:"size_in_bytes"`
		Type                  string `json:"type"`
		ShortLivedDownloadURL string `json:"short_lived_download_url"`
		VersionName           string `json:"version_name"`
		VersionCode           string `json:"version_code"`
	} `json:"artifacts"`
	CreatedAt  string `json:"created_at"`
	StartedAt  string `json:"started_at"`
	FinishedAt string `json:"finished_at"`
}

// GetBuild returns one build's detail from the typed v3 API.
func (c *Client) GetBuild(ctx context.Context, buildID string) (Build, error) {
	result, err := c.do(ctx, request{
		method:     "GET",
		base:       c.baseURLV3,
		path:       "/api/v3/builds/" + url.PathEscape(buildID),
		idempotent: true,
	})
	if err != nil {
		return Build{}, err
	}

	var payload struct {
		Data v3Build `json:"data"`
	}
	if err := json.Unmarshal(result.Body, &payload); err != nil {
		return Build{}, decodeError("build", err)
	}
	return payload.Data.toBuild(), nil
}

func (b v3Build) toBuild() Build {
	build := Build{
		BuildSummary: BuildSummary{
			ID:           b.ID,
			AppID:        b.AppID,
			Status:       b.Status,
			WorkflowID:   b.Workflow.ID,
			WorkflowName: b.Workflow.Name,
			Branch:       b.Branch,
			Tag:          b.Tag,
			Index:        b.Index,
			CreatedAt:    parseAPITime(b.CreatedAt),
			StartedAt:    parseAPITime(b.StartedAt),
			FinishedAt:   parseAPITime(b.FinishedAt),
		},
		CommitHash:            b.Commit.Hash,
		CommitSubject:         firstLine(b.Commit.Message),
		CommitAuthor:          b.Commit.AuthorName,
		PullRequestNumber:     b.PullRequest.Number,
		XcodeVersion:          b.Config.XcodeVersion,
		FlutterVersion:        b.Config.FlutterVersion,
		Platforms:             b.Config.Platforms,
		AppStoreConnectStatus: b.AppStoreConnectStatus,
	}

	for _, raw := range b.Artifacts {
		build.Artifacts = append(build.Artifacts, Artifact{
			Name:        raw.Name,
			SizeBytes:   raw.SizeInBytes,
			Type:        raw.Type,
			URL:         stripQuery(raw.ShortLivedDownloadURL),
			VersionName: raw.VersionName,
			VersionCode: raw.VersionCode,
		})
	}
	return build
}

// GetBuildActions returns the build's steps in execution order.
func (c *Client) GetBuildActions(ctx context.Context, buildID string) ([]BuildAction, error) {
	result, err := c.do(ctx, request{
		method:     "GET",
		base:       c.baseURLV3,
		path:       "/api/v3/builds/" + url.PathEscape(buildID) + "/actions",
		query:      url.Values{"page_size": {strconv.Itoa(maxPageSize)}},
		idempotent: true,
	})
	if err != nil {
		return nil, err
	}

	var payload struct {
		Data []struct {
			ID         string `json:"id"`
			Name       string `json:"name"`
			Type       string `json:"type"`
			Status     string `json:"status"`
			StartedAt  string `json:"started_at"`
			FinishedAt string `json:"finished_at"`
		} `json:"data"`
	}
	if err := json.Unmarshal(result.Body, &payload); err != nil {
		return nil, decodeError("build actions", err)
	}

	actions := make([]BuildAction, 0, len(payload.Data))
	for _, raw := range payload.Data {
		actions = append(actions, BuildAction{
			ID:         raw.ID,
			Name:       raw.Name,
			Type:       raw.Type,
			Status:     raw.Status,
			StartedAt:  parseAPITime(raw.StartedAt),
			FinishedAt: parseAPITime(raw.FinishedAt),
		})
	}
	return actions, nil
}

// parseAPITime accepts the layouts the two APIs use and returns the zero time for anything
// else, so an unexpected format degrades into an omitted field rather than an error.
func parseAPITime(value string) time.Time {
	if value == "" {
		return time.Time{}
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05.999Z0700", "2006-01-02T15:04:05"} {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed.UTC()
		}
	}
	return time.Time{}
}

// firstLine keeps a commit subject and drops the body — the subject is what identifies a build.
func firstLine(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	return strings.TrimSpace(line)
}

// stripQuery removes the signature from a pre-signed artifact URL. The redaction middleware
// would catch it anyway; doing it here means the value is clean before it is ever formatted.
func stripQuery(rawURL string) string {
	base, _, _ := strings.Cut(rawURL, "?")
	return base
}
