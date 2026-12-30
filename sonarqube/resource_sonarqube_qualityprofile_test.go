package sonarqube

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"

	"github.com/hashicorp/go-retryablehttp"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func init() {
	resource.AddTestSweepers("sonarqube_qualityprofile", &resource.Sweeper{
		Name: "sonarqube_qualityprofile",
		F:    testSweepSonarqubeQualityProfileSweeper,
	})
}

func testSweepSonarqubeQualityProfileSweeper(r string) error {
	return nil
}

func testAccSonarqubeQualityProfileBasicConfig(rnd string, name string, language string) string {
	return fmt.Sprintf(`
		resource "sonarqube_qualityprofile" "%[1]s" {
			name     = "%[2]s"
			language = "%[3]s"
		}`, rnd, name, language)
}

func TestAccSonarqubeQualityProfileBasic(t *testing.T) {
	rnd := generateRandomResourceName()
	name := "sonarqube_qualityprofile." + rnd

	resource.Test(t, resource.TestCase{
		PreCheck:  func() { testAccPreCheck(t) },
		Providers: testAccProviders,
		Steps: []resource.TestStep{
			{
				Config: testAccSonarqubeQualityProfileBasicConfig(rnd, "testAccSonarqubeQualityProfile", "js"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(name, "name", "testAccSonarqubeQualityProfile"),
					resource.TestCheckResourceAttr(name, "language", "js"),
				),
			},
			{
				ResourceName:      name,
				ImportState:       true,
				ImportStateVerify: true,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(name, "name", "testAccSonarqubeQualityProfile"),
					resource.TestCheckResourceAttr(name, "language", "js"),
					resource.TestCheckResourceAttrSet(name, "key"),
				),
			},
		},
	})
}

func testAccSonarqubeQualityProfileDefaultConfig(rnd string, name string, language string, isDefault bool) string {
	return fmt.Sprintf(`
		resource "sonarqube_qualityprofile" "%[1]s" {
			name       = "%[2]s"
			language   = "%[3]s"
			is_default = %[4]t
		}`, rnd, name, language, isDefault)
}

func testAccCaptureQualityProfileKey(resourceName string, dst *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[resourceName]
		if !ok {
			return fmt.Errorf("not found: %s", resourceName)
		}
		if rs.Primary.ID == "" {
			return fmt.Errorf("empty ID for %s", resourceName)
		}
		if rs.Primary.Attributes["key"] != rs.Primary.ID {
			return fmt.Errorf("%s key %q does not match ID %q", resourceName, rs.Primary.Attributes["key"], rs.Primary.ID)
		}
		*dst = rs.Primary.ID
		return nil
	}
}

func testAccCheckQualityProfileKeyUnchanged(resourceName string, expected *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[resourceName]
		if !ok {
			return fmt.Errorf("not found: %s", resourceName)
		}
		if rs.Primary.ID != *expected {
			return fmt.Errorf("%s ID changed from %q to %q (resource was recreated)", resourceName, *expected, rs.Primary.ID)
		}
		if rs.Primary.Attributes["key"] != *expected {
			return fmt.Errorf("%s key changed from %q to %q (resource was recreated)", resourceName, *expected, rs.Primary.Attributes["key"])
		}
		return nil
	}
}

func testAccCheckQualityProfileRuleKeyUnchanged(resourceName string, expectedProfileKey *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[resourceName]
		if !ok {
			return fmt.Errorf("not found: %s", resourceName)
		}
		if rs.Primary.Attributes["key"] != *expectedProfileKey {
			return fmt.Errorf("%s key changed from %q to %q", resourceName, *expectedProfileKey, rs.Primary.Attributes["key"])
		}
		return nil
	}
}

func testAccCheckBuiltInQualityProfileIsDefault(t *testing.T, language string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		body := testAccSonarqubeDirectRequest(t, "GET", "/api/qualityprofiles/search", url.Values{"language": {language}}, http.StatusOK)
		var list GetQualityProfileList
		if err := json.Unmarshal(body, &list); err != nil {
			return err
		}
		for _, p := range list.Profiles {
			if p.Language == language && p.IsDefault {
				if !p.IsBuiltIn {
					return fmt.Errorf("expected built-in profile to be default for %q, got custom profile %q", language, p.Name)
				}
				return nil
			}
		}
		return fmt.Errorf("no default quality profile found for language %q", language)
	}
}

func TestAccSonarqubeQualityProfileToggleDefault(t *testing.T) {
	rnd := generateRandomResourceName()
	name := "sonarqube_qualityprofile." + rnd
	profileName := "testAccQualityProfileToggle-" + rnd
	var initialKey string

	resource.Test(t, resource.TestCase{
		PreCheck:  func() { testAccPreCheck(t) },
		Providers: testAccProviders,
		Steps: []resource.TestStep{
			{
				Config: testAccSonarqubeQualityProfileDefaultConfig(rnd, profileName, "java", false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(name, "name", profileName),
					resource.TestCheckResourceAttr(name, "language", "java"),
					resource.TestCheckResourceAttr(name, "is_default", "false"),
					testAccCaptureQualityProfileKey(name, &initialKey),
				),
			},
			{
				Config: testAccSonarqubeQualityProfileDefaultConfig(rnd, profileName, "java", true),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(name, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(name, "is_default", "true"),
					testAccCheckQualityProfileKeyUnchanged(name, &initialKey),
				),
			},
			{
				Config: testAccSonarqubeQualityProfileDefaultConfig(rnd, profileName, "java", false),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(name, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(name, "is_default", "false"),
					testAccCheckQualityProfileKeyUnchanged(name, &initialKey),
					testAccCheckBuiltInQualityProfileIsDefault(t, "java"),
				),
			},
		},
	})
}

func testAccSonarqubeQualityProfileSwapDefaultConfig(rnd string, firstIsDefault bool) string {
	return fmt.Sprintf(`
		resource "sonarqube_qualityprofile" "%[1]s_a" {
			name       = "testAccQPSwap-%[1]s-a"
			language   = "java"
			is_default = %[2]t
		}

		resource "sonarqube_qualityprofile_activate_rule" "%[1]s_a_rule" {
			key  = sonarqube_qualityprofile.%[1]s_a.key
			rule = "java:S1481"
		}

		resource "sonarqube_qualityprofile" "%[1]s_b" {
			name       = "testAccQPSwap-%[1]s-b"
			language   = "java"
			is_default = %[3]t
		}

		resource "sonarqube_qualityprofile_activate_rule" "%[1]s_b_rule" {
			key  = sonarqube_qualityprofile.%[1]s_b.key
			rule = "java:S1135"
		}`, rnd, firstIsDefault, !firstIsDefault)
}

func TestAccSonarqubeQualityProfileSwapDefault(t *testing.T) {
	rnd := generateRandomResourceName()
	profileA := "sonarqube_qualityprofile." + rnd + "_a"
	profileB := "sonarqube_qualityprofile." + rnd + "_b"
	ruleA := "sonarqube_qualityprofile_activate_rule." + rnd + "_a_rule"
	ruleB := "sonarqube_qualityprofile_activate_rule." + rnd + "_b_rule"
	var keyA, keyB string

	resource.Test(t, resource.TestCase{
		PreCheck:  func() { testAccPreCheck(t) },
		Providers: testAccProviders,
		Steps: []resource.TestStep{
			{
				Config: testAccSonarqubeQualityProfileSwapDefaultConfig(rnd, true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(profileA, "is_default", "true"),
					resource.TestCheckResourceAttr(profileB, "is_default", "false"),
					testAccCaptureQualityProfileKey(profileA, &keyA),
					testAccCaptureQualityProfileKey(profileB, &keyB),
					testAccCheckQualityProfileRuleKeyUnchanged(ruleA, &keyA),
					testAccCheckQualityProfileRuleKeyUnchanged(ruleB, &keyB),
				),
			},
			{
				Config: testAccSonarqubeQualityProfileSwapDefaultConfig(rnd, false),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(profileA, plancheck.ResourceActionUpdate),
						plancheck.ExpectResourceAction(profileB, plancheck.ResourceActionUpdate),
						plancheck.ExpectResourceAction(ruleA, plancheck.ResourceActionNoop),
						plancheck.ExpectResourceAction(ruleB, plancheck.ResourceActionNoop),
					},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(profileA, "is_default", "false"),
					resource.TestCheckResourceAttr(profileB, "is_default", "true"),
					testAccCheckQualityProfileKeyUnchanged(profileA, &keyA),
					testAccCheckQualityProfileKeyUnchanged(profileB, &keyB),
					testAccCheckQualityProfileRuleKeyUnchanged(ruleA, &keyA),
					testAccCheckQualityProfileRuleKeyUnchanged(ruleB, &keyB),
				),
			},
			{
				Config: testAccSonarqubeQualityProfileSwapDefaultConfig(rnd, true),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(profileA, plancheck.ResourceActionUpdate),
						plancheck.ExpectResourceAction(profileB, plancheck.ResourceActionUpdate),
						plancheck.ExpectResourceAction(ruleA, plancheck.ResourceActionNoop),
						plancheck.ExpectResourceAction(ruleB, plancheck.ResourceActionNoop),
					},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(profileA, "is_default", "true"),
					resource.TestCheckResourceAttr(profileB, "is_default", "false"),
					testAccCheckQualityProfileKeyUnchanged(profileA, &keyA),
					testAccCheckQualityProfileKeyUnchanged(profileB, &keyB),
					testAccCheckQualityProfileRuleKeyUnchanged(ruleA, &keyA),
					testAccCheckQualityProfileRuleKeyUnchanged(ruleB, &keyB),
				),
			},
		},
	})
}

func TestDefaultBuiltInQualityProfileName(t *testing.T) {
	tests := []struct {
		name     string
		language string
		profiles []GetQualityProfile
		want     string
	}{
		{
			name:     "legacy Sonar way preferred over other built-ins",
			language: "py",
			profiles: []GetQualityProfile{
				{Name: "Sonar way Recommended", Language: "py", IsBuiltIn: true},
				{Name: "Sonar way", Language: "py", IsBuiltIn: true},
				{Name: "custom", Language: "py", IsBuiltIn: false},
			},
			want: "Sonar way",
		},
		{
			name:     "SonarQube 2026.5+ prefers Sonar way core",
			language: "py",
			profiles: []GetQualityProfile{
				{Name: "Sonar way comprehensive", Language: "py", IsBuiltIn: true},
				{Name: "Sonar way extended", Language: "py", IsBuiltIn: true},
				{Name: "Sonar way core", Language: "py", IsBuiltIn: true},
				{Name: "Sonar agentic AI", Language: "py", IsBuiltIn: true},
			},
			want: "Sonar way core",
		},
		{
			name:     "language with only Sonar way comprehensive falls back to first built-in",
			language: "json",
			profiles: []GetQualityProfile{
				{Name: "Sonar way comprehensive", Language: "json", IsBuiltIn: true},
			},
			want: "Sonar way comprehensive",
		},
		{
			name:     "ignores custom profiles and other languages",
			language: "py",
			profiles: []GetQualityProfile{
				{Name: "Sonar way", Language: "js", IsBuiltIn: true},
				{Name: "Sonar way", Language: "py", IsBuiltIn: false},
				{Name: "Sonar way core", Language: "py", IsBuiltIn: false},
				{Name: "Custom Built-in", Language: "py", IsBuiltIn: true},
			},
			want: "Custom Built-in",
		},
		{
			name:     "empty profile list falls back to Sonar way",
			language: "py",
			profiles: nil,
			want:     "Sonar way",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := defaultBuiltInQualityProfileName(tc.profiles, tc.language); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestUpdateDefaultQualityProfileDoesNotClobberParallelSwap(t *testing.T) {
	var mu sync.Mutex
	defaultProfile := "profile-a"
	var setDefaultCalls []string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/api/qualityprofiles/search":
			resp := GetQualityProfileList{
				Profiles: []GetQualityProfile{
					{Key: "builtin-key", Name: "Sonar way core", Language: "py", IsBuiltIn: true, IsDefault: defaultProfile == "Sonar way core"},
					{Key: "key-a", Name: "profile-a", Language: "py", IsBuiltIn: false, IsDefault: defaultProfile == "profile-a"},
					{Key: "key-b", Name: "profile-b", Language: "py", IsBuiltIn: false, IsDefault: defaultProfile == "profile-b"},
				},
			}
			_ = json.NewEncoder(w).Encode(resp)
		case "/api/qualityprofiles/set_default":
			qp := r.URL.Query().Get("qualityProfile")
			setDefaultCalls = append(setDefaultCalls, qp)
			defaultProfile = qp
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	parsedURL, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	client := retryablehttp.NewClient()
	client.Logger = nil
	conf := &ProviderConfiguration{
		httpClient:   client,
		sonarQubeURL: *parsedURL,
	}

	res := resourceSonarqubeQualityProfile()

	// Order 1: profile-b becomes default first, then profile-a unsets default.
	// profile-a must see live state is already non-default and must NOT reset to Sonar way core.
	dB := res.TestResourceData()
	dB.SetId("key-b")
	_ = dB.Set("name", "profile-b")
	_ = dB.Set("language", "py")
	_ = dB.Set("is_default", true)

	dA := res.TestResourceData()
	dA.SetId("key-a")
	_ = dA.Set("name", "profile-a")
	_ = dA.Set("language", "py")
	_ = dA.Set("is_default", false)

	if err := updateDefaultQualityProfile(dB, conf); err != nil {
		t.Fatalf("updateDefaultQualityProfile(B) failed: %v", err)
	}
	if err := updateDefaultQualityProfile(dA, conf); err != nil {
		t.Fatalf("updateDefaultQualityProfile(A) failed: %v", err)
	}

	mu.Lock()
	if defaultProfile != "profile-b" {
		mu.Unlock()
		t.Fatalf("expected defaultProfile to remain profile-b, got %q (calls: %v)", defaultProfile, setDefaultCalls)
	}
	if len(setDefaultCalls) != 1 || setDefaultCalls[0] != "profile-b" {
		mu.Unlock()
		t.Fatalf("expected single set_default call for profile-b, got %v", setDefaultCalls)
	}
	mu.Unlock()

	// Delete of profile-a (which is no longer default live) must also NOT clobber profile-b.
	if err := unsetDefaultQualityProfileIfCurrent("key-a", "py", conf); err != nil {
		t.Fatalf("unsetDefaultQualityProfileIfCurrent(A) failed: %v", err)
	}
	mu.Lock()
	if defaultProfile != "profile-b" {
		mu.Unlock()
		t.Fatalf("expected defaultProfile to remain profile-b after deleting A, got %q (calls: %v)", defaultProfile, setDefaultCalls)
	}
	mu.Unlock()

	// Delete of profile-b (which IS default live) must fall back to Sonar way core.
	if err := unsetDefaultQualityProfileIfCurrent("key-b", "py", conf); err != nil {
		t.Fatalf("unsetDefaultQualityProfileIfCurrent(B) failed: %v", err)
	}
	mu.Lock()
	if defaultProfile != "Sonar way core" {
		mu.Unlock()
		t.Fatalf("expected defaultProfile to fall back to Sonar way core, got %q (calls: %v)", defaultProfile, setDefaultCalls)
	}
	mu.Unlock()
}
