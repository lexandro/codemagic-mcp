package codemagic

import (
	"context"
	"encoding/json"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

// App is the narrow shape the tools expose. Everything else the API returns is dropped here,
// so no upstream field can reach the model by accident.
type App struct {
	ID            string
	Name          string
	RepositoryURL string
	Provider      string
	DefaultBranch string
	ProjectType   string
	Archived      bool
	LastBuildID   string
}

// AppDetail adds the configuration an agent needs before starting a build.
type AppDetail struct {
	App
	Branches  []string
	Workflows []NamedRef
	// VariableGroupNames lists environment variable group names. Values are never fetched:
	// the endpoint that returns them is deliberately never called.
	VariableGroupNames []string
}

// NamedRef is an id/name pair — the smallest useful reference shape.
type NamedRef struct {
	ID   string
	Name string
}

// v1App mirrors the legacy /apps payload. The v3 app schema carries no repository, which is
// the field an agent most needs to tell two similarly named apps apart, so v1 is the source
// for both list_apps and get_app.
type v1App struct {
	ID          string `json:"_id"`
	AppName     string `json:"appName"`
	ProjectType string `json:"projectType"`
	Archived    bool   `json:"archived"`
	LastBuildID string `json:"lastBuildId"`
	Repository  struct {
		HTMLURL       string `json:"htmlUrl"`
		Provider      string `json:"provider"`
		DefaultBranch string `json:"defaultBranch"`
	} `json:"repository"`
	Branches  []string                         `json:"branches"`
	Workflows map[string]struct{ Name string } `json:"workflows"`
}

func (a v1App) toApp() App {
	return App{
		ID:            a.ID,
		Name:          a.AppName,
		RepositoryURL: a.Repository.HTMLURL,
		Provider:      a.Repository.Provider,
		DefaultBranch: a.Repository.DefaultBranch,
		ProjectType:   a.ProjectType,
		Archived:      a.Archived,
		LastBuildID:   a.LastBuildID,
	}
}

// ListApps returns the applications the token can see, optionally filtered by name.
// The filter is applied here rather than upstream because the legacy endpoint has none.
func (c *Client) ListApps(ctx context.Context, nameFilter string) ([]App, error) {
	result, err := c.do(ctx, request{
		method:     "GET",
		base:       c.baseURLV1,
		path:       "/apps",
		idempotent: true,
	})
	if err != nil {
		return nil, err
	}

	var payload struct {
		Applications []v1App `json:"applications"`
	}
	if err := json.Unmarshal(result.Body, &payload); err != nil {
		return nil, decodeError("app list", err)
	}

	apps := make([]App, 0, len(payload.Applications))
	for _, raw := range payload.Applications {
		app := raw.toApp()
		if matchesNameFilter(app.Name, nameFilter) {
			apps = append(apps, app)
		}
	}
	sort.Slice(apps, func(i, j int) bool { return apps[i].Name < apps[j].Name })
	return apps, nil
}

// GetApp returns one app's configuration, including its variable group names.
// A failure to read variable groups is not fatal: the rest of the answer is still useful.
func (c *Client) GetApp(ctx context.Context, appID string) (AppDetail, error) {
	result, err := c.do(ctx, request{
		method:     "GET",
		base:       c.baseURLV1,
		path:       "/apps/" + url.PathEscape(appID),
		idempotent: true,
	})
	if err != nil {
		return AppDetail{}, err
	}

	var payload struct {
		Application v1App `json:"application"`
	}
	if err := json.Unmarshal(result.Body, &payload); err != nil {
		return AppDetail{}, decodeError("app", err)
	}

	detail := AppDetail{
		App:       payload.Application.toApp(),
		Branches:  payload.Application.Branches,
		Workflows: workflowRefs(payload.Application),
	}
	if groups, err := c.listVariableGroupNames(ctx, appID); err == nil {
		detail.VariableGroupNames = groups
	}
	return detail, nil
}

// listVariableGroupNames returns group names only. The v3 variable-group schema carries no
// values, and the endpoint that does is never called from this server.
func (c *Client) listVariableGroupNames(ctx context.Context, appID string) ([]string, error) {
	result, err := c.do(ctx, request{
		method:     "GET",
		base:       c.baseURLV3,
		path:       "/api/v3/apps/" + url.PathEscape(appID) + "/variable-groups",
		query:      url.Values{"page_size": {strconv.Itoa(maxPageSize)}},
		idempotent: true,
	})
	if err != nil {
		return nil, err
	}

	var payload struct {
		Data []struct {
			Name string `json:"name"`
		} `json:"data"`
	}
	if err := json.Unmarshal(result.Body, &payload); err != nil {
		return nil, decodeError("variable groups", err)
	}

	names := make([]string, 0, len(payload.Data))
	for _, group := range payload.Data {
		if group.Name != "" {
			names = append(names, group.Name)
		}
	}
	sort.Strings(names)
	return names, nil
}

// workflowRefs flattens the workflow map into a stable, sorted list.
func workflowRefs(app v1App) []NamedRef {
	refs := make([]NamedRef, 0, len(app.Workflows))
	for id, workflow := range app.Workflows {
		refs = append(refs, NamedRef{ID: id, Name: workflow.Name})
	}
	sort.Slice(refs, func(i, j int) bool { return refs[i].ID < refs[j].ID })
	return refs
}

// matchesNameFilter splits the filter on whitespace and requires every token to appear in the
// name, case-insensitively — the same semantics as the v3 API's own name filter.
func matchesNameFilter(name, filter string) bool {
	if filter == "" {
		return true
	}
	lowered := strings.ToLower(name)
	for _, token := range strings.Fields(strings.ToLower(filter)) {
		if !strings.Contains(lowered, token) {
			return false
		}
	}
	return true
}
