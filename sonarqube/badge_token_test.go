package sonarqube

import "testing"

func TestBadgeTokenSensitivityNextMajor(t *testing.T) {
	p := Provider()
	for name, sensitive := range map[string]bool{
		"resource":    p.ResourcesMap["sonarqube_project"].Schema["badge_token"].Sensitive,
		"data source": p.DataSourcesMap["sonarqube_project"].Schema["badge_token"].Sensitive,
	} {
		if !sensitive {
			t.Errorf("%s badge_token must be sensitive", name)
		}
	}
}
