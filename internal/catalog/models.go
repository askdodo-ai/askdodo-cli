package catalog

import (
	"fmt"
	"sort"
	"strings"
)

func sortedKeys(object Object) []string {
	keys := make([]string, 0, len(object))
	for key := range object {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
func inspect(opts Options, rows []Object) ([]Object, error) {
	if opts.Command == "models" && opts.Type == "all" {
		results := []Object{}
		for _, kind := range []string{"text", "video", "image", "audio"} {
			selected := []Object{}
			for _, row := range rows {
				typ, _ := rowType(row)
				if typ == kind {
					selected = append(selected, row)
				}
			}
			local := opts
			local.Type = kind
			items, err := inspect(local, selected)
			if err != nil {
				return nil, err
			}
			results = append(results, items...)
		}
		sort.SliceStable(results, func(i, j int) bool {
			if results[i]["id"] == results[j]["id"] {
				return text(results[i]["type"]) < text(results[j]["type"])
			}
			return text(results[i]["id"]) < text(results[j]["id"])
		})
		return results, nil
	}
	results := []Object{}
	ids := uniqueStrings(opts.IDs)
	if len(ids) == 0 {
		seen := map[string]bool{}
		for _, row := range rows {
			seen[text(row["id"])] = true
		}
		for id := range seen {
			ids = append(ids, id)
		}
		sort.Strings(ids)
	}
	search := strings.ToLower(opts.Search)
	for _, id := range ids {
		matches := matching(rows, id)
		if search != "" {
			found := false
			for _, row := range matches {
				found = found || strings.Contains(strings.ToLower(id+" "+text(row["name"])), search)
			}
			if !found {
				continue
			}
		}
		if len(matches) == 0 {
			results = append(results, Object{"id": id, "status": "missing", "reasons": []string{"Exact model ID is absent"}})
			continue
		}
		kind, _ := rowType(matches[0])
		ambiguous := kind == "text" && len(matches) != 1
		for _, row := range matches {
			t, _ := rowType(row)
			ambiguous = ambiguous || t != kind
		}
		if ambiguous {
			results = append(results, Object{"id": id, "status": "ambiguous", "reasons": []string{"Exact ID has ambiguous catalog declarations"}})
			continue
		}
		name, hasName := matches[0]["name"]
		if !hasName {
			name = id
		}
		item := Object{"id": id, "type": kind, "name": name, "configuration_count": len(matches), "status": "available", "reasons": []string{}}
		if kind == "text" {
			claims, err := privacy(matches[0], opts)
			if err != nil {
				return nil, err
			}
			copyInto(item, claims)
			if claims["status"] == "eligible" && opts.Command != "privacy" {
				item["status"] = "available"
			}
			spec, _ := object(matches[0]["dodo"])
			protocols, exists := spec["protocols"]
			if !exists {
				protocols = []any{}
			}
			values, ok := array(protocols)
			if !ok {
				return nil, fmt.Errorf("invalid text route protocols")
			}
			for _, v := range values {
				if _, ok := v.(string); !ok {
					return nil, fmt.Errorf("invalid text route protocols")
				}
			}
			item["protocols"] = protocols
			tools := spec["tools"]
			if tools != nil {
				if _, ok := tools.(bool); !ok {
					return nil, fmt.Errorf("invalid text route tools claim")
				}
			} else {
				tools = "unknown"
			}
			item["tools"] = tools
			if opts.Command == "privacy" {
				item["scope"] = "inference prompts and responses"
				item["unverified"] = []string{"end-to-end encryption", "request attestation", "uploaded file retention", "tool data retention", "account and billing record retention"}
				if (item["zero_data_retention"] == "unknown" || item["tee"] == "unknown") && item["status"] == "eligible" {
					item["status"] = "unknown"
					item["reasons"] = []string{"One or more privacy claims are not declared"}
				}
			}
		} else {
			capabilities := map[string]bool{}
			for _, row := range matches {
				if row["capability"] != nil {
					capabilities[fmt.Sprint(row["capability"])] = true
				}
			}
			names := []string{}
			for name := range capabilities {
				names = append(names, name)
			}
			sort.Strings(names)
			item["capabilities"] = names
		}
		if opts.Command == "show" {
			item["configurations"] = matches
		}
		results = append(results, item)
	}
	return results, nil
}
