package terminal

import (
	"fmt"
	"slices"
	"strings"

	"github.com/hzhq1255/kswitch/internal/catalog"
)

func parseTags(value string) []string {
	var tags []string
	for _, tag := range strings.Split(value, ",") {
		tag = strings.TrimSpace(tag)
		if tag != "" && !slices.Contains(tags, tag) {
			tags = append(tags, tag)
		}
	}
	return tags
}

type suggestions struct{ groups, tags []string }

func (s *suggestions) add(metadata catalog.Metadata) {
	if metadata.Group != "" && !slices.Contains(s.groups, metadata.Group) {
		s.groups = append(s.groups, metadata.Group)
	}
	for _, tag := range metadata.Tags {
		if !slices.Contains(s.tags, tag) {
			s.tags = append(s.tags, tag)
		}
	}
}

func (a app) form(context string, metadata *catalog.Metadata, values suggestions) error {
	if a.console.metadataFunc != nil {
		return a.console.metadataFunc(context, metadata, values)
	}
	fmt.Fprintln(a.console.out, a.lang.text("Enter keeps the value, - clears optional fields, /cancel cancels. Use ?text to find groups or tags."))
	var err error
	if metadata.Name, err = a.field("Name", metadata.Name, nil); err != nil {
		return err
	}
	if err = metadata.Validate(); err != nil {
		return err
	}
	if metadata.Group, err = a.field("Group", metadata.Group, append([]string{}, values.groups...)); err != nil {
		return err
	}
	value, err := a.field("Tags (comma-separated)", strings.Join(metadata.Tags, ","), append([]string{}, values.tags...))
	if err != nil {
		return err
	}
	metadata.Tags = parseTags(value)
	metadata.Description, err = a.field("Description", metadata.Description, nil)
	return err
}

func (a app) field(label, old string, choices []string) (string, error) {
	for {
		value, err := a.console.ask(fmt.Sprintf(a.lang.text("%s [%s]: "), a.lang.text(label), display(old)))
		if err != nil {
			return "", err
		}
		switch value {
		case "/cancel":
			return "", errCancelled
		case "":
			return old, nil
		case "-":
			return "", nil
		}
		if choices != nil && strings.HasPrefix(value, "?") {
			for _, option := range choices {
				if strings.Contains(strings.ToLower(option), strings.ToLower(value[1:])) {
					fmt.Fprintln(a.console.out, display(option))
				}
			}
			continue
		}
		return value, nil
	}
}
