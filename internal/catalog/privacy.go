package catalog

import "fmt"

func privacy(row Object, opts Options) (Object, error) {
	spec, ok := object(row["dodo"])
	if !ok {
		return nil, fmt.Errorf("text route dodo metadata must be an object")
	}
	claims := Object{}
	reasons := []string{}
	uncertain := false
	for _, requirement := range []struct {
		field    string
		required bool
	}{{"zero_data_retention", opts.RequireZDR}, {"tee", opts.RequireTEE}} {
		raw := spec[requirement.field]
		if raw != nil {
			if _, ok := raw.(bool); !ok {
				return nil, fmt.Errorf("invalid privacy boolean: %s", requirement.field)
			}
		}
		claims[requirement.field] = raw
		if raw == nil {
			claims[requirement.field] = "unknown"
		}
		if requirement.required && !same(raw, true) {
			reason := " is explicitly false"
			if raw == nil {
				reason = " is not declared"
				uncertain = true
			}
			reasons = append(reasons, requirement.field+reason)
		}
	}
	status := "eligible"
	if uncertain {
		status = "unknown"
	} else if len(reasons) > 0 {
		status = "excluded"
	}
	claims["status"] = status
	claims["reasons"] = reasons
	return claims, nil
}
