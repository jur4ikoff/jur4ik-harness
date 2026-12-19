package cli

import (
	"strings"

	"charm.land/lipgloss/v2"
)

const maxCommandRows = 6

type commandSuggestion struct {
	value       string
	description string
	hasOptions  bool
}

func (m model) commandSuggestions() []commandSuggestion {
	if m.commandDismissed || m.cancelRequest != nil {
		return nil
	}
	input := strings.TrimLeft(m.input.Value(), " \t")
	if !strings.HasPrefix(input, "/") {
		return nil
	}

	name, argument, hasArgument := strings.Cut(input, " ")
	var matches []commandSuggestion
	for _, command := range m.commands {
		if hasArgument {
			if !strings.EqualFold(name, command.Name) {
				continue
			}
			query := strings.ToLower(strings.TrimSpace(argument))
			for _, option := range command.Options {
				if strings.Contains(strings.ToLower(option.Value), query) {
					matches = append(matches, commandSuggestion{
						value: command.Name + " " + option.Value, description: option.Description,
					})
				}
			}
		} else {
			query := strings.ToLower(strings.TrimPrefix(name, "/"))
			if strings.Contains(strings.ToLower(command.Name), query) || strings.Contains(strings.ToLower(command.Description), query) {
				matches = append(matches, commandSuggestion{
					value: command.Name, description: command.Description, hasOptions: len(command.Options) > 0,
				})
			}
		}
	}
	return matches
}

func (m model) commandMenuRows() int {
	headerHeight := 0
	if header := m.header(); header != "" {
		headerHeight = lipgloss.Height(header)
	}
	return max(0, min(maxCommandRows, m.height-headerHeight-7))
}

func (m model) selectedCommand(suggestions []commandSuggestion) commandSuggestion {
	return suggestions[min(m.commandIndex, len(suggestions)-1)]
}

func (m *model) completeCommand(suggestion commandSuggestion) {
	value := suggestion.value
	if suggestion.hasOptions {
		value += " "
	}
	m.input.SetValue(value)
	m.input.CursorEnd()
	m.commandIndex = 0
	m.commandDismissed = false
	m.resize(m.width, m.height)
}

func (m model) commandMenu() string {
	suggestions := m.commandSuggestions()
	rows := min(m.commandMenuRows(), len(suggestions))
	if rows == 0 || m.width < 20 {
		return ""
	}

	selected := min(m.commandIndex, len(suggestions)-1)
	start := max(0, selected-rows+1)
	width := m.width - 4
	lines := make([]string, 0, rows)
	for index := start; index < min(start+rows, len(suggestions)); index++ {
		suggestion := suggestions[index]
		marker := "  "
		style := lipgloss.NewStyle().Foreground(lightBlue)
		if index == selected {
			marker = "› "
			style = lipgloss.NewStyle().Foreground(blue).Background(lipgloss.Color("#173B56")).Bold(true)
		}
		text := marker + suggestion.value + "   " + suggestion.description
		lines = append(lines, style.Width(width).MaxWidth(width).MaxHeight(1).Render(text))
	}
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(blue).
		Padding(0, 1).Render(strings.Join(lines, "\n"))
}
