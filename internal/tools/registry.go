// Package tools holds the model-callable tools and a minimal registry for
// exposing them to the OpenAI chat completions API.
package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"

	openai "github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/shared"
)

// Tool is a callable function exposed to the model.
type Tool struct {
	Name        string
	Description string
	Parameters  map[string]any
	Run         func(requestContext context.Context, args json.RawMessage) (string, error)
}

// Registry holds a set of tools keyed by name.
type Registry struct {
	tools map[string]Tool
}

// NewRegistry creates a registry containing the given tools.
func NewRegistry(tools ...Tool) *Registry {
	registry := &Registry{tools: make(map[string]Tool, len(tools))}
	for _, t := range tools {
		registry.Register(t)
	}
	return registry
}

// Register adds or replaces a tool in the registry.
func (registry *Registry) Register(t Tool) {
	registry.tools[t.Name] = t
}

// Names returns the registered tool names sorted alphabetically.
func (registry *Registry) Names() []string {
	names := make([]string, 0, len(registry.tools))
	for name := range registry.tools {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// Specs returns the OpenAI tool definitions sorted by name, keeping the
// request byte-stable so prompt cache hits are preserved.
func (registry *Registry) Specs() []openai.ChatCompletionToolUnionParam {
	names := make([]string, 0, len(registry.tools))
	for name := range registry.tools {
		names = append(names, name)
	}
	sort.Strings(names)

	specs := make([]openai.ChatCompletionToolUnionParam, 0, len(names))
	for _, name := range names {
		t := registry.tools[name]
		specs = append(specs, openai.ChatCompletionFunctionTool(shared.FunctionDefinitionParam{
			Name:        t.Name,
			Description: openai.String(t.Description),
			Parameters:  shared.FunctionParameters(t.Parameters),
		}))
	}
	return specs
}

// Execute runs the named tool with raw JSON arguments. Failures are returned
// as "error: ..." strings so the model can recover rather than aborting.
func (registry *Registry) Execute(requestContext context.Context, name string, rawArgs json.RawMessage) string {
	t, ok := registry.tools[name]
	if !ok {
		return fmt.Sprintf("error: unknown tool %q", name)
	}
	out, err := t.Run(requestContext, rawArgs)
	if err != nil {
		return fmt.Sprintf("error: %v", err)
	}
	return out
}

// DefaultTools returns the built-in tools.
func DefaultTools() []Tool {
	return []Tool{
		NewSendProgressTool(),
		NewListGroupMembersTool(),
		NewCreateFileTool(),
		NewEditFileTool(),
		NewDeleteFileTool(),
		NewSendFileTool(),
		NewReadFileTool(),
		NewListFilesTool(),
		NewZipFilesTool(),
		NewReminderTool(),
		NewDownloadMediaTool(),
	}
}
