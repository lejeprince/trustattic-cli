package action

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"

	jsonpatch "github.com/evanphx/json-patch/v5"
	"github.com/google/uuid"
	"gopkg.in/yaml.v3"

	"github.com/trustattic/trustattic-cli/internal/client"
)

// ErrScheduleChanged is returned when the schedule is not what the editor was opened on, so nothing is sent.
var ErrScheduleChanged = errors.New("the schedule changed since the editor opened, so nothing was sent: press E to edit the new version")

// readEditable reads the schedule as the API gives it now, and refuses a paused one.
func readEditable(ctx context.Context, api client.ClientWithResponsesInterface, slug string, id uuid.UUID) (map[string]json.RawMessage, error) {
	schedule, err := readSchedule(ctx, api, slug, id)
	if err != nil {
		return nil, err
	}
	if string(schedule["status"]) == `"`+string(client.DISABLED)+`"` {
		return nil, fmt.Errorf("update schedule: %w", ErrSchedulePaused)
	}
	return schedule, nil
}

// ReadScheduleForEdit returns the whole schedule as the API gives it, as JSON. A paused schedule is refused.
func ReadScheduleForEdit(ctx context.Context, api client.ClientWithResponsesInterface, slug string, id uuid.UUID) ([]byte, error) {
	schedule, err := readEditable(ctx, api, slug, id)
	if err != nil {
		return nil, err
	}
	doc, err := json.Marshal(schedule)
	if err != nil {
		return nil, fmt.Errorf("encode schedule: %w", err)
	}
	return doc, nil
}

// SendScheduleEdit replaces the schedule with edited, after it reads the schedule again: when it is no longer original, nothing is sent. The API has no version check, so a small window remains between that read and the write.
func SendScheduleEdit(ctx context.Context, api client.ClientWithResponsesInterface, slug string, id uuid.UUID, original, edited []byte) error {
	current, err := ReadScheduleForEdit(ctx, api, slug, id)
	if err != nil {
		return err
	}
	// A run moves these two without anyone editing the schedule.
	for _, doc := range []*[]byte{&current, &original} {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(*doc, &fields); err != nil {
			return fmt.Errorf("parse schedule: %w", err)
		}
		delete(fields, "last_run")
		delete(fields, "next_run")
		if *doc, err = json.Marshal(fields); err != nil {
			return fmt.Errorf("encode schedule: %w", err)
		}
	}
	if !jsonpatch.Equal(current, original) {
		return ErrScheduleChanged
	}
	_, err = putSchedule(ctx, api, slug, id, edited)
	return err
}

// JSONToYAML is a JSON document as block YAML. The scalars are copied as written, so numbers keep their digits, and an empty list stays a list.
func JSONToYAML(doc []byte) ([]byte, error) {
	var node yaml.Node
	if err := yaml.Unmarshal(doc, &node); err != nil {
		return nil, fmt.Errorf("parse json: %w", err)
	}
	block(&node)
	var out bytes.Buffer
	encoder := yaml.NewEncoder(&out)
	encoder.SetIndent(2)
	if err := encoder.Encode(&node); err != nil {
		return nil, fmt.Errorf("encode yaml: %w", err)
	}
	if err := encoder.Close(); err != nil {
		return nil, fmt.Errorf("encode yaml: %w", err)
	}
	return out.Bytes(), nil
}

// block drops the JSON style of a node and its children, so the encoder writes block YAML and quotes only what needs it.
func block(n *yaml.Node) {
	n.Style = 0
	for _, child := range n.Content {
		block(child)
	}
}

// YAMLToJSON is a YAML document as JSON. A scalar that looks like a date stays the text it was written as.
func YAMLToJSON(doc []byte) ([]byte, error) {
	var node yaml.Node
	if err := yaml.Unmarshal(doc, &node); err != nil {
		return nil, fmt.Errorf("parse yaml: %w", err)
	}
	v, err := plain(&node)
	if err != nil {
		return nil, fmt.Errorf("parse yaml: %w", err)
	}
	out, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("encode json: %w", err)
	}
	return out, nil
}

// plain is a YAML node as the values encoding/json writes.
func plain(n *yaml.Node) (any, error) {
	switch n.Kind {
	case yaml.DocumentNode:
		if len(n.Content) == 0 {
			return nil, errors.New("the document is empty")
		}
		return plain(n.Content[0])
	case yaml.AliasNode:
		return nil, errors.New("aliases are not supported")
	case yaml.MappingNode:
		object := make(map[string]any, len(n.Content)/2)
		for i := 0; i < len(n.Content); i += 2 {
			value, err := plain(n.Content[i+1])
			if err != nil {
				return nil, err
			}
			object[n.Content[i].Value] = value
		}
		return object, nil
	case yaml.SequenceNode:
		list := make([]any, len(n.Content))
		for i, item := range n.Content {
			value, err := plain(item)
			if err != nil {
				return nil, err
			}
			list[i] = value
		}
		return list, nil
	}
	if n.ShortTag() == "!!timestamp" {
		return n.Value, nil
	}
	var value any
	if err := n.Decode(&value); err != nil {
		return nil, err
	}
	return value, nil
}
