package commands

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/urfave/cli/v3"
)

type CompletionOptions struct {
	Shell string
	Tree  []CompletionNode
}
type CompletionNode struct {
	Path     string
	Children []string
	Flags    []CompletionFlag
}
type CompletionFlag struct {
	Name       string
	TakesValue bool
}

var completionName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

func completionCommand(handler Handler) *cli.Command {
	return &cli.Command{Name: "completion", Usage: "Print a static bash, zsh, or fish completion script without network access", ArgsUsage: "bash|zsh|fish", Action: func(ctx context.Context, cmd *cli.Command) error {
		if cmd.Args().Len() != 1 {
			return fmt.Errorf("completion requires bash, zsh, or fish")
		}
		shell := cmd.Args().First()
		if shell != "bash" && shell != "zsh" && shell != "fish" {
			return fmt.Errorf("completion supports bash, zsh, and fish")
		}
		return handler(ctx, Invocation{JSON: cmd.Bool("json"), Completion: &CompletionOptions{Shell: shell, Tree: completionTree(cmd.Root())}})
	}}
}

// Capture names and value-taking metadata from the actual command tree, never
// defaults or flag values. Scripts remain offline instead of executing the CLI.
func completionTree(root *cli.Command) []CompletionNode {
	nodes := []CompletionNode{}
	var visit func(*cli.Command, string, []CompletionFlag)
	visit = func(command *cli.Command, path string, inherited []CompletionFlag) {
		flags := map[string]bool{}
		for _, flag := range inherited {
			flags[flag.Name] = flag.TakesValue
		}
		for _, flag := range command.Flags {
			takes := false
			if typed, ok := flag.(interface{ TakesValue() bool }); ok {
				takes = typed.TakesValue()
			}
			for _, name := range flag.Names() {
				if completionName.MatchString(name) {
					flags[name] = takes
				}
			}
		}
		flags["help"] = false
		node := CompletionNode{Path: path}
		for name, takes := range flags {
			node.Flags = append(node.Flags, CompletionFlag{Name: name, TakesValue: takes})
		}
		sort.Slice(node.Flags, func(i, j int) bool { return node.Flags[i].Name < node.Flags[j].Name })
		for _, child := range command.Commands {
			if completionName.MatchString(child.Name) && !child.Hidden && child.Name != "help" {
				node.Children = append(node.Children, child.Name)
			}
		}
		sort.Strings(node.Children)
		nodes = append(nodes, node)
		for _, child := range command.Commands {
			if !completionName.MatchString(child.Name) || child.Hidden || child.Name == "help" {
				continue
			}
			childPath := strings.TrimSpace(path + " " + child.Name)
			visit(child, childPath, node.Flags)
		}
	}
	visit(root, "", nil)
	return nodes
}
