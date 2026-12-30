"""Human output rendered exclusively from the same JSON result payload."""

import json


def _table(headers, rows):
    strings = [[str(value) if value is not None else "—" for value in row] for row in rows]
    widths = [max([len(headers[index])] + [len(row[index]) for row in strings]) for index in range(len(headers))]
    return ["  ".join(value.ljust(width) for value, width in zip(headers, widths)).rstrip()] + [
        "  ".join(value.ljust(width) for value, width in zip(row, widths)).rstrip() for row in strings]


def _label(value):
    if isinstance(value, bool):
        return "yes" if value else "no"
    if value is None:
        return "unknown"
    return str(value)


def render(payload):
    kind, results = payload.get("kind"), payload.get("results", [])
    lines = []
    if kind == "catalog_estimate":
        lines.append("API catalog estimate · no job submitted")
        lines.append("Conditions  " + json.dumps(payload.get("conditions", {}), ensure_ascii=False, sort_keys=True))
        lines.append("")
        lines.extend(_table(["Model", "Seconds", "Per unit USD", "Total USD", "Credits", "Budget", "Status"], [
            [row.get("id"), row.get("seconds", "—"), row.get("unit_usd"), row.get("total_usd"), row.get("credits"),
             "within" if row.get("within_budget") is True else "over" if row.get("within_budget") is False else "—", row.get("status")]
            for row in results]))
    elif kind == "model_catalog":
        lines.extend(_table(["Model", "Type", "Name", "Configurations", "Capabilities", "Status"], [
            [row.get("id"), row.get("type"), row.get("name", ""), row.get("configuration_count"), ", ".join(row.get("capabilities", [])), row.get("status")]
            for row in results]))
    elif kind == "model_details":
        for row in results:
            lines.append(str(row.get("id")) + " · " + str(row.get("type")) + " · " + str(row.get("status")))
            lines.append("Configurations  " + str(row.get("configuration_count", 0)))
            for configuration in row.get("configurations", []):
                lines.append(json.dumps(configuration, ensure_ascii=False, sort_keys=True))
    elif kind == "privacy_claims":
        lines.extend(_table(["Model", "Zero retention", "TEE", "Status"], [
            [row.get("id"), _label(row.get("zero_data_retention")), _label(row.get("tee")), row.get("status")] for row in results]))
        for row in results:
            for key in ("scope", "unverified"):
                if row.get(key):
                    lines.append(str(row["id"]) + " " + key + "  " + json.dumps(row[key], ensure_ascii=False))
    else:
        lines.append(json.dumps(results, ensure_ascii=False))
    for row in results:
        reasons = row.get("reasons", [])
        if reasons:
            lines.append(str(row.get("id")) + "  " + "; ".join(str(reason) for reason in reasons))
        if row.get("hint"):
            lines.append("Next  " + str(row["hint"]))
    if payload.get("note"):
        lines.append(str(payload["note"]))
    lines.append("")
    lines.append("Source  " + _metadata(payload.get("source")))
    lines.append("As of   " + _metadata(payload.get("fetched_at")) + (" · explicit offline snapshot" if payload.get("offline") else ""))
    if not payload.get("complete", True):
        lines.append("Incomplete: some candidates could not be fully assessed.")
    return "\n".join(lines)


def _metadata(value):
    return value if isinstance(value, str) else json.dumps(value, ensure_ascii=False, sort_keys=True)
