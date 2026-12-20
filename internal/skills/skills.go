package skills

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

var validName = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

type Skill struct {
	Name        string `yaml:"name"`
	Description string `yaml:"description"`
	Path        string `yaml:"-"`
}

// Discover scans immediate skill directories. Missing roots are treated as empty.
func Discover(root string) ([]Skill, error) {
	entries, err := os.ReadDir(root)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var skills []Skill
	names := map[string]bool{}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		path := filepath.Join(root, entry.Name(), "SKILL.md")
		f, err := os.Open(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		info, err := os.Lstat(path)
		if err != nil {
			f.Close()
			return nil, err
		}
		if !info.Mode().IsRegular() {
			f.Close()
			return nil, fmt.Errorf("%s is not a regular file", path)
		}
		scanner := bufio.NewScanner(f)
		scanner.Buffer(make([]byte, 4096), 1024*1024)
		if !scanner.Scan() || strings.TrimSpace(scanner.Text()) != "---" {
			f.Close()
			return nil, fmt.Errorf("%s: missing YAML frontmatter", path)
		}
		var header strings.Builder
		closed := false
		for scanner.Scan() {
			if strings.TrimSpace(scanner.Text()) == "---" {
				closed = true
				break
			}
			header.WriteString(scanner.Text())
			header.WriteByte('\n')
		}
		scanErr := scanner.Err()
		f.Close()
		if scanErr != nil {
			return nil, scanErr
		}
		if !closed {
			return nil, fmt.Errorf("%s: unclosed YAML frontmatter", path)
		}
		var skill Skill
		if err := yaml.Unmarshal([]byte(header.String()), &skill); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		if !validName.MatchString(skill.Name) || skill.Name != entry.Name() || strings.TrimSpace(skill.Description) == "" {
			return nil, fmt.Errorf("%s: invalid name or description", path)
		}
		if names[skill.Name] {
			return nil, fmt.Errorf("duplicate skill %q", skill.Name)
		}
		names[skill.Name] = true
		skill.Path = path
		skills = append(skills, skill)
	}
	sort.Slice(skills, func(i, j int) bool { return skills[i].Name < skills[j].Name })
	return skills, nil
}
