package sonarqube

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

// Project used in CreateProjectResponse
type Project struct {
	Key       string `json:"key"`
	Name      string `json:"name"`
	Qualifier string `json:"qualifier"`
}

// GetProject for unmarshalling response body from getting project details
type GetProject struct {
	Component ProjectComponent `json:"component"`
}

// ProjectComponents used in GetProject
type ProjectComponent struct {
	Key          string   `json:"key"`
	Name         string   `json:"name"`
	Description  string   `json:"description"`
	Qualifier    string   `json:"qualifier"`
	AnalysisDate string   `json:"analysisDate"`
	Version      string   `json:"version"`
	Tags         []string `json:"tags,omitempty"`
	Visibility   string   `json:"visibility"`
	BadgeToken   string   `json:"token,omitempty"`
}

// CreateProjectResponse for unmarshalling response body of project creation
type CreateProjectResponse struct {
	Project Project `json:"project"`
}

// BadgeTokenResponse for unmarshalling response body of badge token endpoint
type BadgeTokenResponse struct {
	Token string `json:"token"`
}

// Returns the resource represented by this file.
func resourceSonarqubeProject() *schema.Resource {
	return &schema.Resource{
		Description:   "Provides a Sonarqube Project resource. This can be used to create and manage Sonarqube Project.",
		CustomizeDiff: projectBadgeTokenCustomizeDiff,
		Create:        resourceSonarqubeProjectCreate,
		Read:          resourceSonarqubeProjectRead,
		Update:        resourceSonarqubeProjectUpdate,
		Delete:        resourceSonarqubeProjectDelete,
		Importer: &schema.ResourceImporter{
			State: resourceSonarqubeProjectImport,
		},

		// Define the fields of this schema.
		Schema: map[string]*schema.Schema{
			"name": {
				Type:        schema.TypeString,
				Required:    true,
				ForceNew:    true,
				Description: "The name of the Project to create. Changing it creates a new project, which loses the project's analysis history, because SonarQube has no API to rename a project. To rename one, let the next analysis set the name through `sonar.projectName` and add `lifecycle { ignore_changes = [name] }`.",
			},
			"project": {
				Type:        schema.TypeString,
				Required:    true,
				Description: "Key of the project. Maximum length 400. All letters, digits, dash, underscore, period or colon. Changing it updates the key in place and keeps the project's history.",
			},
			"visibility": {
				Type:         schema.TypeString,
				Optional:     true,
				Default:      "public",
				Description:  "Whether the created project should be visible to everyone, or only specific user/groups. If no visibility is specified, the default project visibility of the organization will be used. Valid values are `public` and `private`.",
				ValidateFunc: validation.StringInSlice([]string{"public", "private"}, false),
			},
			"tags": {
				Type:     schema.TypeList,
				Optional: true,
				ForceNew: false,
				Elem: &schema.Schema{
					Type: schema.TypeString,
				},
				Description: "A list of tags to put on the project.",
			},
			"retrieve_badge_token": {
				Type:        schema.TypeBool,
				Optional:    true,
				Default:     true,
				Description: "Retrieve and store the project's badge token. Set to false to omit it from state and avoid calling the badge-token endpoint. Existing state history is not changed.",
			},
			"badge_token": {
				Type:        schema.TypeString,
				Computed:    true,
				Sensitive:   true,
				Description: "The badge token for the project.",
			},
			"setting": {
				Type:        schema.TypeList,
				Optional:    true,
				ForceNew:    false,
				Description: "A list of settings associated to the project",
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"key": {
							Type:        schema.TypeString,
							Required:    true,
							Description: "Setting key",
						},
						"value": {
							Type:        schema.TypeString,
							Optional:    true,
							Description: "Setting a value for the supplied key",
						},
						"values": {
							Type:        schema.TypeList,
							Optional:    true,
							Description: "Setting multi values for the supplied key",
							Elem: &schema.Schema{
								Type: schema.TypeString,
							},
						},
						"field_values": {
							Type:        schema.TypeList,
							Optional:    true,
							Description: "Setting field values for the supplied key",
							Elem: &schema.Schema{
								Type: schema.TypeMap,
								Elem: schema.TypeString,
							},
						},
					},
					Description: "The definition of a Setting to be used by this Portfolio as documented in the `setting` block below.",
				},
			},
		},
	}
}

func projectSetTags(d *schema.ResourceData, m interface{}, sonarQubeURL url.URL) error {
	sonarQubeURL.Path = strings.TrimSuffix(sonarQubeURL.Path, "/") + "/api/project_tags/set"

	// TODO: Create a helper file for convertListToCSV or something. This is used in Portfolio too
	var tags []string
	for _, v := range d.Get("tags").([]interface{}) {
		tags = append(tags, fmt.Sprint(v))
	}
	tagsCSV := strings.Trim(strings.Join(strings.Fields(fmt.Sprint(tags)), ","), "[]")
	sonarQubeURL.RawQuery = url.Values{
		"project": []string{d.Get("project").(string)},
		"tags":    []string{tagsCSV},
	}.Encode()

	resp, err := httpRequestHelper(
		m.(*ProviderConfiguration).httpClient,
		"POST",
		sonarQubeURL.String(),
		http.StatusNoContent,
		"resourceSonarqubePortfolioCreate",
	)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	return nil
}

func resourceSonarqubeProjectCreate(d *schema.ResourceData, m interface{}) error {
	sonarQubeURL := m.(*ProviderConfiguration).sonarQubeURL
	sonarQubeURL.Path = strings.TrimSuffix(sonarQubeURL.Path, "/") + "/api/projects/create"

	sonarQubeURL.RawQuery = url.Values{
		"name":       []string{d.Get("name").(string)},
		"project":    []string{d.Get("project").(string)},
		"visibility": []string{d.Get("visibility").(string)},
	}.Encode()

	resp, err := httpRequestHelper(
		m.(*ProviderConfiguration).httpClient,
		"POST",
		sonarQubeURL.String(),
		http.StatusOK,
		"resourceSonarqubeProjectCreate",
	)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	err = projectSetTags(d, m, m.(*ProviderConfiguration).sonarQubeURL)
	if err != nil {
		return err
	}

	// Decode response into struct
	projectResponse := CreateProjectResponse{}
	err = json.NewDecoder(resp.Body).Decode(&projectResponse)
	if err != nil {
		return fmt.Errorf("resourceSonarqubeProjectCreate: Failed to decode json into struct: %+v", err)
	}

	d.SetId(projectResponse.Project.Key)

	// Set settings
	_, err = synchronizeSettings(d, m)
	if err != nil {
		return fmt.Errorf("resourceSonarqubeProjectCreate: Failed to sync project settings: %+v", err)
	}

	return resourceSonarqubeProjectRead(d, m)
}

func resourceSonarqubeProjectRead(d *schema.ResourceData, m interface{}) error {
	// Older states and imports may not contain the new boolean. Preserve the
	// published default while distinguishing an explicitly configured false.
	retrieveBadgeToken := true
	if value, exists := d.GetOkExists("retrieve_badge_token"); exists {
		retrieveBadgeToken = value.(bool)
	}
	if err := d.Set("retrieve_badge_token", retrieveBadgeToken); err != nil {
		return err
	}
	sonarQubeURL := m.(*ProviderConfiguration).sonarQubeURL
	sonarQubeURL.Path = strings.TrimSuffix(sonarQubeURL.Path, "/") + "/api/components/show"
	sonarQubeURL.RawQuery = url.Values{
		"component": []string{d.Get("project").(string)},
	}.Encode()

	resp, err := httpRequestHelper(
		m.(*ProviderConfiguration).httpClient,
		"GET",
		sonarQubeURL.String(),
		http.StatusOK,
		"resourceSonarqubeProjectRead",
	)
	if err != nil {
		if resp.StatusCode == http.StatusNotFound {
			resp.Body.Close()
			d.SetId("")
			return nil
		}
		return err
	}
	defer resp.Body.Close()

	// Decode response into struct
	projectReadResponse := GetProject{}

	err = json.NewDecoder(resp.Body).Decode(&projectReadResponse)
	if err != nil {
		return fmt.Errorf("resourceSonarqubeProjectRead: Failed to decode json into struct: %+v", err)
	}

	if retrieveBadgeToken {
		// Get badge token
		badgeTokenURL := m.(*ProviderConfiguration).sonarQubeURL
		badgeTokenURL.Path = strings.TrimSuffix(badgeTokenURL.Path, "/") + "/api/project_badges/token"
		badgeTokenURL.RawQuery = url.Values{
			"project": []string{d.Get("project").(string)},
		}.Encode()

		badgeResp, err := httpRequestHelper(
			m.(*ProviderConfiguration).httpClient,
			"GET",
			badgeTokenURL.String(),
			http.StatusOK,
			"resourceSonarqubeProjectRead",
		)
		if err != nil {
			return fmt.Errorf("resourceSonarqubeProjectRead: Failed to get badge token: %+v", err)
		}
		defer badgeResp.Body.Close()

		// Decode badge token response
		badgeTokenResponse := BadgeTokenResponse{}
		err = json.NewDecoder(badgeResp.Body).Decode(&badgeTokenResponse)
		if err != nil {
			return fmt.Errorf("resourceSonarqubeProjectRead: Failed to decode badge token json: %+v", err)
		}

		// Set the token in the project component
		projectReadResponse.Component.BadgeToken = badgeTokenResponse.Token

	}

	d.SetId(projectReadResponse.Component.Key)
	errName := d.Set("name", projectReadResponse.Component.Name)
	errProject := d.Set("project", projectReadResponse.Component.Key)
	errVisibility := d.Set("visibility", projectReadResponse.Component.Visibility)
	var badgeToken interface{}
	if retrieveBadgeToken {
		badgeToken = projectReadResponse.Component.BadgeToken
	}
	errToken := d.Set("badge_token", badgeToken)
	if err := errors.Join(errName, errProject, errVisibility, errToken); err != nil {
		return err
	}

	// Get settings
	var projectSettings []Setting
	if _, ok := d.GetOk("setting"); ok {
		componentSettings := d.Get("setting").([]interface{})
		projectSettings, err = getComponentSettings(d.Id(), m)
		if err != nil {
			return fmt.Errorf("resourceSonarqubeProjectRead: Failed to read project settings: %+v", err)
		}

		settings := projectSettingsState(componentSettings, projectSettings)
		if err := d.Set("setting", settings); err != nil {
			return err
		}
	}

	if len(projectReadResponse.Component.Tags) > 0 {
		err = d.Set("tags", projectReadResponse.Component.Tags)
	}

	return err
}

// projectSettingsState keeps the configured settings in their order, followed by any other
// setting set on the project. Older versions could write a setting with every field
// null into state, which d.Get returns as a nil element.
func projectSettingsState(componentSettings []interface{}, projectSettings []Setting) []interface{} {
	var settings []interface{}
	var settingsKey []string
	for _, s := range componentSettings {
		setting, ok := s.(map[string]interface{})
		if !ok {
			continue
		}
		key, _ := setting["key"].(string)
		for _, apiSetting := range projectSettings {
			if key == apiSetting.Key {
				settings = append(settings, apiSetting.ToMap())
				settingsKey = append(settingsKey, apiSetting.Key)
			}
		}
	}
	for _, apiSetting := range projectSettings {
		if !apiSetting.Inherited && !slices.Contains(settingsKey, apiSetting.Key) {
			settings = append(settings, apiSetting.ToMap())
			settingsKey = append(settingsKey, apiSetting.Key)
		}
	}
	return settings
}

func resourceSonarqubeProjectUpdate(d *schema.ResourceData, m interface{}) error {
	// handle project key updates (api/projects/update_key)
	// MUST happen before other updates that reference the project key
	if d.HasChange("project") {
		oldKey, newKey := d.GetChange("project")

		sonarQubeURL := m.(*ProviderConfiguration).sonarQubeURL
		sonarQubeURL.Path = strings.TrimSuffix(sonarQubeURL.Path, "/") + "/api/projects/update_key"
		sonarQubeURL.RawQuery = url.Values{
			"from": []string{oldKey.(string)},
			"to":   []string{newKey.(string)},
		}.Encode()

		resp, err := httpRequestHelper(
			m.(*ProviderConfiguration).httpClient,
			"POST",
			sonarQubeURL.String(),
			http.StatusNoContent,
			"resourceSonarqubeProjectUpdate",
		)
		if err != nil {
			return fmt.Errorf("error updating Sonarqube project key: %+v", err)
		}
		defer resp.Body.Close()

		// Update the id like in github provider (https://github.com/integrations/terraform-provider-github/blob/b7e63d63c59b9b1df9c6d05204bdaa1b349e8c8a/github/resource_github_repository.go#L746-L750)
		d.SetId(newKey.(string))
	}

	// handle default updates (api/users/update)
	if d.HasChange("visibility") {
		sonarQubeURL := m.(*ProviderConfiguration).sonarQubeURL
		sonarQubeURL.Path = strings.TrimSuffix(sonarQubeURL.Path, "/") + "/api/projects/update_visibility"
		sonarQubeURL.RawQuery = url.Values{
			"project":    []string{d.Get("project").(string)},
			"visibility": []string{d.Get("visibility").(string)},
		}.Encode()

		resp, err := httpRequestHelper(
			m.(*ProviderConfiguration).httpClient,
			"POST",
			sonarQubeURL.String(),
			http.StatusNoContent,
			"resourceSonarqubeProjectUpdate",
		)
		if err != nil {
			return fmt.Errorf("error updating Sonarqube project: %+v", err)
		}
		defer resp.Body.Close()
	}

	if d.HasChanges("tags") {
		err := projectSetTags(d, m, m.(*ProviderConfiguration).sonarQubeURL)
		if err != nil {
			return fmt.Errorf("error updating Sonarqube selection mode: %+v", err)
		}
	}

	if d.HasChange("setting") {
		_, err := synchronizeSettings(d, m)
		if err != nil {
			return fmt.Errorf("failed to sync project settings: %+v", err)
		}
	}

	return resourceSonarqubeProjectRead(d, m)
}

func resourceSonarqubeProjectDelete(d *schema.ResourceData, m interface{}) error {
	sonarQubeURL := m.(*ProviderConfiguration).sonarQubeURL
	sonarQubeURL.Path = strings.TrimSuffix(sonarQubeURL.Path, "/") + "/api/projects/delete"
	sonarQubeURL.RawQuery = url.Values{
		"project": []string{d.Get("project").(string)},
	}.Encode()

	resp, err := httpRequestHelper(
		m.(*ProviderConfiguration).httpClient,
		"POST",
		sonarQubeURL.String(),
		http.StatusNoContent,
		"resourceSonarqubeProjectDelete",
	)
	if err != nil {
		// Already gone, e.g. removed in the UI or the project was deleted: nothing to do.
		if resp.StatusCode == http.StatusNotFound {
			resp.Body.Close()
			return nil
		}
		return err
	}
	defer resp.Body.Close()

	return nil
}

func resourceSonarqubeProjectImport(d *schema.ResourceData, m interface{}) ([]*schema.ResourceData, error) {
	const metadataOnlySuffix = "?retrieve_badge_token=false"
	retrieveBadgeToken := !strings.HasSuffix(d.Id(), metadataOnlySuffix)
	d.SetId(strings.TrimSuffix(d.Id(), metadataOnlySuffix))
	errProject := d.Set("project", d.Id())
	errRetrieve := d.Set("retrieve_badge_token", retrieveBadgeToken)
	return []*schema.ResourceData{d}, errors.Join(errProject, errRetrieve)
}

// Recompute dependents in the same apply when badge retrieval changes.
func projectBadgeTokenCustomizeDiff(_ context.Context, d *schema.ResourceDiff, _ interface{}) error {
	if d.Id() != "" && d.HasChange("retrieve_badge_token") {
		return d.SetNewComputed("badge_token")
	}
	return nil
}
