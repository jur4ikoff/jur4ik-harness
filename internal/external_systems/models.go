package externalsystems

import (
	"fmt"
	"os"
	"sort"

	"gopkg.in/yaml.v3"
)

// ConfiguredModels returns the model route names from the LiteLLM configuration.
func ConfiguredModels(path string) ([]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read LiteLLM config: %w", err)
	}
	var cfg struct {
		Models []struct {
			Name string `yaml:"model_name"`
		} `yaml:"model_list"`
	}
	if err = yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse LiteLLM config: %w", err)
	}
	names := make([]string, 0, len(cfg.Models))
	seen := map[string]bool{}
	for _, model := range cfg.Models {
		if model.Name != "" && !seen[model.Name] {
			seen[model.Name] = true
			names = append(names, model.Name)
		}
	}
	sort.Strings(names)
	return names, nil
}
