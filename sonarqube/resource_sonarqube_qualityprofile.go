package sonarqube

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

// QualityProfile struct
type QualityProfile struct {
	IsDefault    bool   `json:"isDefault,omitempty"`
	IsInherited  bool   `json:"isInherited,omitempty"`
	Language     string `json:"language"`
	LanguageName string `json:"languageName"`
	Name         string `json:"name"`
	Key          string `json:"key"`
}

// CreateQualityProfileResponse for unmarshalling response body from creating quality profiles
type CreateQualityProfileResponse struct {
	Profile  QualityProfile `json:"profile"`
	Warnings []string       `json:"warnings"`
}

// GetQualityProfileList for unmarshalling response body of quality gate get
type GetQualityProfileList struct {
	Profiles []GetQualityProfile `json:"profiles"`
}

// GetQualityProfile for unmarshalling response body of quality gate get
type GetQualityProfile struct {
	Key                       string                   `json:"key"`
	Name                      string                   `json:"name"`
	Language                  string                   `json:"language"`
	LanguageName              string                   `json:"languageName"`
	IsInherited               bool                     `json:"isInherited"`
	IsBuiltIn                 bool                     `json:"isBuiltIn"`
	ActiveRuleCount           int                      `json:"activeRuleCount"`
	ActiveDeprecatedRuleCount int                      `json:"activeDeprecatedRuleCount"`
	IsDefault                 bool                     `json:"isDefault"`
	RuleUpdatedAt             string                   `json:"ruleUpdatedAt"`
	LastUsed                  string                   `json:"lastUsed"`
	Actions                   GetQualityProfileActions `json:"actions"`
}

// GetQualityProfileActions for unmarshalling response body of quality gate get
type GetQualityProfileActions struct {
	Edit              bool `json:"edit"`
	SetAsDefault      bool `json:"setAsDefault"`
	Copy              bool `json:"copy"`
	Delete            bool `json:"delete"`
	AssociateProjects bool `json:"associateProjects"`
}

// Returns the resource represented by this file.
func resourceSonarqubeQualityProfile() *schema.Resource {
	return &schema.Resource{
		Description: "Provides a Sonarqube Quality Profile resource. This can be used to create and manage Sonarqube Quality Profiles.",
		Create:      resourceSonarqubeQualityProfileCreate,
		Read:        resourceSonarqubeQualityProfileRead,
		Update:      resourceSonarqubeQualityProfileUpdate,
		Delete:      resourceSonarqubeQualityProfileDelete,
		Importer: &schema.ResourceImporter{
			State: resourceSonarqubeQualityProfileImport,
		},

		// Define the fields of this schema.
		Schema: map[string]*schema.Schema{
			"name": {
				Type:        schema.TypeString,
				Required:    true,
				ForceNew:    true,
				Description: "The name of the Quality Profile to create. Maximum length 100",
				ValidateDiagFunc: validation.ToDiagFunc(
					validation.StringLenBetween(0, 100),
				),
			},
			"key": {
				Type:        schema.TypeString,
				Description: "ID of the Sonarqube Quality Profile",
				Computed:    true,
			},
			"language": {
				Type:        schema.TypeString,
				Required:    true,
				ForceNew:    true,
				Description: "Quality profile language. Must be one of \"cs\", \"css\", \"flex\", \"go\", \"java\", \"js\", \"jsp\", \"kotlin\", \"php\", \"py\", \"ruby\", \"scala\", \"ts\", \"vbnet\", \"web\", \"xml\"",
			},
			"is_default": {
				Type:        schema.TypeBool,
				Optional:    true,
				Description: "When set to true this will make the added Quality Profile default",
				Default:     false,
			},
			"parent": {
				Type:        schema.TypeString,
				Optional:    true,
				ForceNew:    true,
				Description: "When a parent is provided the quality profile will inherit it's rules",
			},
		},
	}
}

func resourceSonarqubeQualityProfileCreate(d *schema.ResourceData, m interface{}) error {
	sonarQubeURL := m.(*ProviderConfiguration).sonarQubeURL
	sonarQubeURL.Path = strings.TrimSuffix(sonarQubeURL.Path, "/") + "/api/qualityprofiles/create"

	sonarQubeURL.RawQuery = url.Values{
		"name":     []string{d.Get("name").(string)},
		"language": []string{d.Get("language").(string)},
	}.Encode()

	resp, err := httpRequestHelper(
		m.(*ProviderConfiguration).httpClient,
		"POST",
		sonarQubeURL.String(),
		http.StatusOK,
		"resourceSonarqubeQualityProfileCreate",
	)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	// Decode response into struct
	qualityProfileResponse := CreateQualityProfileResponse{}
	err = json.NewDecoder(resp.Body).Decode(&qualityProfileResponse)
	if err != nil {
		return fmt.Errorf("resourceSonarqubeQualityProfileCreate: Failed to decode json into struct: %+v", err)
	}

	if d.Get("is_default").(bool) {
		lockUpdateDefaultQualityProfile.Lock()
		err := setDefaultQualityProfile(d.Get("name").(string), d.Get("language").(string), m)
		lockUpdateDefaultQualityProfile.Unlock()
		if err != nil {
			return err
		}
	}
	err = setParentQualityProfile(d, m)
	if err != nil {
		return err
	}

	d.SetId(qualityProfileResponse.Profile.Key)
	return resourceSonarqubeQualityProfileRead(d, m)
}

func resourceSonarqubeQualityProfileRead(d *schema.ResourceData, m interface{}) error {
	sonarQubeURL := m.(*ProviderConfiguration).sonarQubeURL
	sonarQubeURL.Path = strings.TrimSuffix(sonarQubeURL.Path, "/") + "/api/qualityprofiles/search"

	resp, err := httpRequestHelper(
		m.(*ProviderConfiguration).httpClient,
		"GET",
		sonarQubeURL.String(),
		http.StatusOK,
		"resourceSonarqubeQualityProfileRead",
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
	getQualityProfileResponse := GetQualityProfileList{}
	err = json.NewDecoder(resp.Body).Decode(&getQualityProfileResponse)
	if err != nil {
		return fmt.Errorf("resourceSonarqubeQualityProfileRead: Failed to decode json into struct: %+v", err)
	}

	for _, value := range getQualityProfileResponse.Profiles {
		if d.Id() == value.Key {
			d.SetId(value.Key)
			errs := []error{}
			errs = append(errs, d.Set("name", value.Name))
			errs = append(errs, d.Set("language", value.Language))
			errs = append(errs, d.Set("key", value.Key))
			errs = append(errs, d.Set("is_default", value.IsDefault))
			return errors.Join(errs...)
		}
	}

	d.SetId("")
	return nil
}

var lockUpdateDefaultQualityProfile sync.Mutex

func resourceSonarqubeQualityProfileUpdate(d *schema.ResourceData, m interface{}) error {
	if d.HasChange("is_default") {
		if err := updateDefaultQualityProfile(d, m); err != nil {
			return fmt.Errorf("resourceSonarqubeQualityProfileUpdate: Failed to update default quality profile: %+v", err)
		}
	}

	return resourceSonarqubeQualityProfileRead(d, m)
}

func resourceSonarqubeQualityProfileDelete(d *schema.ResourceData, m interface{}) error {
	language := d.Get("language").(string)

	if err := unsetDefaultQualityProfileIfCurrent(d.Id(), language, m); err != nil {
		return err
	}

	sonarQubeURL := m.(*ProviderConfiguration).sonarQubeURL
	sonarQubeURL.Path = strings.TrimSuffix(sonarQubeURL.Path, "/") + "/api/qualityprofiles/delete"

	sonarQubeURL.RawQuery = url.Values{
		"qualityProfile": []string{d.Get("name").(string)},
		"language":       []string{language},
	}.Encode()

	resp, err := httpRequestHelper(
		m.(*ProviderConfiguration).httpClient,
		"POST",
		sonarQubeURL.String(),
		http.StatusNoContent,
		"resourceSonarqubeQualityProfileDelete",
	)
	if err != nil {
		// Already gone, e.g. removed in the UI or the project was deleted: nothing to do.
		if resp.StatusCode == http.StatusNotFound {
			resp.Body.Close()
			return nil
		}
		return fmt.Errorf("resourceSonarqubeQualityProfileDelete: Failed to delete quality profile: %+v", err)
	}
	defer resp.Body.Close()

	return nil
}

func resourceSonarqubeQualityProfileImport(d *schema.ResourceData, m interface{}) ([]*schema.ResourceData, error) {
	if err := resourceSonarqubeQualityProfileRead(d, m); err != nil {
		return nil, err
	}
	return []*schema.ResourceData{d}, nil
}

func searchQualityProfiles(language string, m interface{}) ([]GetQualityProfile, error) {
	sonarQubeURL := m.(*ProviderConfiguration).sonarQubeURL
	sonarQubeURL.Path = strings.TrimSuffix(sonarQubeURL.Path, "/") + "/api/qualityprofiles/search"
	if language != "" {
		sonarQubeURL.RawQuery = url.Values{
			"language": []string{language},
		}.Encode()
	}

	resp, err := httpRequestHelper(
		m.(*ProviderConfiguration).httpClient,
		"GET",
		sonarQubeURL.String(),
		http.StatusOK,
		"searchQualityProfiles",
	)
	if err != nil {
		if resp.StatusCode == http.StatusNotFound {
			resp.Body.Close()
			return nil, nil
		}
		return nil, err
	}
	defer resp.Body.Close()

	getQualityProfileResponse := GetQualityProfileList{}
	err = json.NewDecoder(resp.Body).Decode(&getQualityProfileResponse)
	if err != nil {
		return nil, fmt.Errorf("searchQualityProfiles: Failed to decode json into struct: %+v", err)
	}

	return getQualityProfileResponse.Profiles, nil
}

func updateDefaultQualityProfile(d *schema.ResourceData, m interface{}) error {
	lockUpdateDefaultQualityProfile.Lock()
	defer lockUpdateDefaultQualityProfile.Unlock()

	language := d.Get("language").(string)
	newDefault := d.Get("is_default").(bool)

	profiles, err := searchQualityProfiles(language, m)
	if err != nil {
		return err
	}

	var currentIsDefault bool
	var found bool
	for _, p := range profiles {
		if p.Key == d.Id() {
			currentIsDefault = p.IsDefault
			found = true
			break
		}
	}
	if !found {
		return fmt.Errorf("quality profile %q (%s) not found", d.Id(), language)
	}

	// If we are changing this to NOT be the default, but it is already NOT the default
	// (e.g. because another quality profile was set as default in parallel), do nothing
	// so we do not overwrite the new default with the built-in profile.
	if newDefault == currentIsDefault {
		return nil
	}

	if newDefault {
		return setDefaultQualityProfile(d.Get("name").(string), language, m)
	}

	fallback := defaultBuiltInQualityProfileName(profiles, language)
	return setDefaultQualityProfile(fallback, language, m)
}

func unsetDefaultQualityProfileIfCurrent(key string, language string, m interface{}) error {
	lockUpdateDefaultQualityProfile.Lock()
	defer lockUpdateDefaultQualityProfile.Unlock()

	profiles, err := searchQualityProfiles(language, m)
	if err != nil {
		return err
	}

	for _, p := range profiles {
		if p.Key == key {
			if p.IsDefault {
				fallback := defaultBuiltInQualityProfileName(profiles, language)
				return setDefaultQualityProfile(fallback, language, m)
			}
			return nil
		}
	}

	return nil
}

// defaultBuiltInQualityProfileName returns the built-in profile name to fall back to
// when a custom default quality profile is unset or deleted. SonarQube <= 2026.4 uses
// "Sonar way"; SonarQube 2026.5+ splits built-in profiles into "Sonar way core"
// (the factory default for most languages), "Sonar way extended", and
// "Sonar way comprehensive" (the only built-in for languages such as json/jsp/yaml).
func defaultBuiltInQualityProfileName(profiles []GetQualityProfile, language string) string {
	var sonarWayCore string
	var firstBuiltIn string
	for _, p := range profiles {
		if p.Language != language || !p.IsBuiltIn {
			continue
		}
		if p.Name == "Sonar way" {
			return p.Name
		}
		if p.Name == "Sonar way core" {
			sonarWayCore = p.Name
		}
		if firstBuiltIn == "" {
			firstBuiltIn = p.Name
		}
	}
	if sonarWayCore != "" {
		return sonarWayCore
	}
	if firstBuiltIn != "" {
		return firstBuiltIn
	}
	return "Sonar way"
}

func setDefaultQualityProfile(name string, language string, m interface{}) error {
	sonarQubeURL := m.(*ProviderConfiguration).sonarQubeURL
	sonarQubeURL.Path = strings.TrimSuffix(sonarQubeURL.Path, "/") + "/api/qualityprofiles/set_default"

	sonarQubeURL.RawQuery = url.Values{
		"qualityProfile": []string{name},
		"language":       []string{language},
	}.Encode()

	resp, err := httpRequestHelper(
		m.(*ProviderConfiguration).httpClient,
		"POST",
		sonarQubeURL.String(),
		http.StatusNoContent,
		"setDefaultQualityProfile",
	)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return nil
}

func setParentQualityProfile(d *schema.ResourceData, m interface{}) error {
	sonarQubeURL := m.(*ProviderConfiguration).sonarQubeURL
	sonarQubeURL.Path = strings.TrimSuffix(sonarQubeURL.Path, "/") + "/api/qualityprofiles/change_parent"

	sonarQubeURL.RawQuery = url.Values{
		"qualityProfile":       []string{d.Get("name").(string)},
		"language":             []string{d.Get("language").(string)},
		"parentQualityProfile": []string{d.Get("parent").(string)},
	}.Encode()
	resp, err := httpRequestHelper(
		m.(*ProviderConfiguration).httpClient,
		"POST",
		sonarQubeURL.String(),
		http.StatusNoContent,
		"setParentQualityProfile",
	)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return nil
}
