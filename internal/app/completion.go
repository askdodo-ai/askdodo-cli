package app

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/askdodo-ai/askdodo-cli/internal/commands"
)

func executeCompletion(_ context.Context, inv commands.Invocation, stdout io.Writer) (int, error) {
	script := completionScript(inv.Completion.Shell, inv.Completion.Tree)
	if script == "" {
		return 2, &commandError{2, "Unsupported completion shell or command tree.", "Choose bash, zsh, or fish."}
	}
	payload := map[string]any{"schema_version": 1, "kind": "completion", "complete": true, "offline": true, "submitted": false, "credential_accessed": false, "shell": inv.Completion.Shell, "script": script}
	return writeLocalResult(inv, stdout, payload, 0)
}

// Scripts contain only command/flag names from the current tree. They never
// invoke askdodo or a network tool, inspect credentials, or evaluate user values.
func completionScript(shell string, nodes []commands.CompletionNode) string {
	if len(nodes) == 0 {
		return ""
	}
	switch shell {
	case "bash":
		return bashCompletion(nodes)
	case "zsh":
		return zshCompletion(nodes)
	case "fish":
		return fishCompletion(nodes)
	}
	return ""
}
func completionWords(node commands.CompletionNode) string {
	words := append([]string{}, node.Children...)
	for _, flag := range node.Flags {
		prefix := "--"
		if len(flag.Name) == 1 {
			prefix = "-"
		}
		words = append(words, prefix+flag.Name)
	}
	return strings.Join(words, " ")
}
func knownCompletionPaths(nodes []commands.CompletionNode) string {
	paths := []string{}
	for _, node := range nodes {
		if node.Path != "" {
			paths = append(paths, "'"+node.Path+"'")
		}
	}
	return strings.Join(paths, "|")
}
func bashCompletion(nodes []commands.CompletionNode) string {
	var script strings.Builder
	script.WriteString("# askdodo bash completion: generated from the command tree, static and offline\n_askdodo_completion() {\n  local cur words path='' candidate i\n  cur=\"${COMP_WORDS[COMP_CWORD]}\"\n  for ((i=1; i<COMP_CWORD; i++)); do\n    candidate=\"${path:+$path }${COMP_WORDS[i]}\"\n    case \"$candidate\" in\n      " + knownCompletionPaths(nodes) + ") path=\"$candidate\" ;;\n    esac\n  done\n  case \"$path\" in\n")
	for _, node := range nodes {
		fmt.Fprintf(&script, "    '%s') words='%s' ;;\n", node.Path, completionWords(node))
	}
	script.WriteString("  esac\n  COMPREPLY=( $(compgen -W \"$words\" -- \"$cur\") )\n}\ncomplete -F _askdodo_completion askdodo")
	return script.String()
}
func zshCompletion(nodes []commands.CompletionNode) string {
	var script strings.Builder
	script.WriteString("#compdef askdodo\n# Generated from the command tree; no CLI or network calls.\n_askdodo() {\n  local path='' candidate i\n  local -a candidates\n  for ((i=2; i<CURRENT; i++)); do\n    candidate=\"${path:+$path }${words[i]}\"\n    case \"$candidate\" in\n      " + knownCompletionPaths(nodes) + ") path=\"$candidate\" ;;\n    esac\n  done\n  case \"$path\" in\n")
	for _, node := range nodes {
		fmt.Fprintf(&script, "    '%s') candidates=(%s) ;;\n", node.Path, completionWords(node))
	}
	script.WriteString("  esac\n  compadd -- $candidates\n}\ncompdef _askdodo askdodo")
	return script.String()
}
func fishCompletion(nodes []commands.CompletionNode) string {
	var script strings.Builder
	script.WriteString("# askdodo fish completion: generated from the command tree, static and offline\nfunction _askdodo_context\n  set -l path ''\n  set -l tokens (commandline -opc)\n  for token in $tokens[2..-1]\n    set -l candidate \"$token\"\n    if test -n \"$path\"\n      set candidate \"$path $token\"\n    end\n    switch \"$candidate\"\n      case")
	for _, node := range nodes {
		if node.Path != "" {
			script.WriteString(" '" + node.Path + "'")
		}
	}
	script.WriteString("\n        set path \"$candidate\"\n    end\n  end\n  test \"$path\" = \"$argv[1]\"\nend\ncomplete -c askdodo -f\n")
	for _, node := range nodes {
		condition := "_askdodo_context '" + node.Path + "'"
		if len(node.Children) > 0 {
			fmt.Fprintf(&script, "complete -c askdodo -n \"%s\" -a '%s'\n", condition, strings.Join(node.Children, " "))
		}
		for _, flag := range node.Flags {
			selector := "-l"
			if len(flag.Name) == 1 {
				selector = "-s"
			}
			prefix := ""
			if node.Path != "" {
				prefix = " -n \"" + condition + "\""
			}
			suffix := ""
			if flag.TakesValue {
				suffix = " -r"
			}
			fmt.Fprintf(&script, "complete -c askdodo%s %s %s%s\n", prefix, selector, flag.Name, suffix)
		}
	}
	return strings.TrimSuffix(script.String(), "\n")
}
