"""Human output rendered exclusively from the same JSON result payload."""

from decimal import Decimal
import unicodedata


def _clean(value):
    return ''.join(char for char in str(value) if not unicodedata.category(char).startswith('C'))


def _label(value):
    if isinstance(value, bool):
        return 'yes' if value else 'no'
    if value is None:
        return 'unknown'
    if isinstance(value, (list, tuple)):
        return ', '.join(_label(item) for item in value) or 'none'
    if isinstance(value, dict):
        return '; '.join(_clean(key) + ': ' + _label(item) for key, item in value.items())
    return _clean(value)


def _table(headers, rows):
    strings = [[_label(value) for value in row] for row in rows]
    widths = [max([len(headers[index])] + [len(row[index]) for row in strings]) for index in range(len(headers))]
    return ['  '.join(value.ljust(width) for value, width in zip(headers, widths)).rstrip()] + [
        '  '.join(value.ljust(width) for value, width in zip(row, widths)).rstrip() for row in strings]


def _budget(row):
    remaining = row.get('budget_remaining_usd')
    if remaining is None:
        return '—'
    amount = Decimal(remaining)
    return '$' + format(abs(amount), 'f') + (' left' if amount >= 0 else ' over')


def _setting(parameter):
    if not isinstance(parameter, dict):
        return 'unknown'
    return _label(parameter.get('values')) + ' (default ' + _label(parameter.get('default')) + ')'


def _references(configuration):
    limits = configuration.get('input_limits')
    if not isinstance(limits, dict):
        return 'unknown'
    parts = []
    for name in ('reference_image', 'reference_audio', 'reference_video'):
        item = limits.get(name)
        label = name.removeprefix('reference_')
        if not isinstance(item, dict):
            parts.append(label + ': unknown')
            continue
        required = item.get('required')
        status = 'required' if required is True else 'optional' if required is False else 'unknown'
        details = [status]
        for key, title in (('min_count', 'min'), ('max_count', 'max'), ('max_duration_seconds', 'max seconds')):
            if key in item:
                details.append(title + ' ' + _label(item[key]))
        parts.append(label + ': ' + ', '.join(details))
    return '; '.join(parts)


def _conditions(conditions):
    if conditions.get('type') == 'video':
        seconds = conditions.get('seconds')
        duration = ', '.join(str(item) + 's' for item in seconds) if isinstance(seconds, list) else str(seconds) + 's'
        return ['API estimate · text to video · ' + _label(conditions.get('resolution')) + ' · ' +
                _label(conditions.get('aspect_ratio')) + ' · sound ' + ('on' if conditions.get('audio') else 'off') +
                ' · no references', str(conditions.get('clips')) + ' clips × ' + duration + ' · no extras' +
                (' · budget $' + _label(conditions['budget_usd']) if conditions.get('budget_usd') is not None else '')]
    return ['API estimate · text · uncached input and output · external tool fees excluded',
            _label(conditions.get('requests')) + ' requests × ' + _label(conditions.get('input_tokens')) +
            ' input / ' + _label(conditions.get('output_tokens')) + ' output tokens' +
            (' · budget $' + _label(conditions['budget_usd']) if conditions.get('budget_usd') is not None else '')]


def render(payload):
    kind, results = payload.get('kind'), payload.get('results', [])
    conditions = payload.get('conditions', {})
    lines = []
    if kind == 'catalog_estimate':
        lines.extend(_conditions(conditions))
        lines.append('')
        if conditions.get('type') == 'video':
            groups = list(dict.fromkeys(row.get('seconds') for row in results))
            for seconds in groups:
                if len(groups) > 1:
                    lines.append(str(seconds) + ' seconds · independent alternatives')
                lines.extend(_table(['Model', 'Per clip USD', 'Total USD', 'Credits', 'Budget', 'Status'], [
                    [row.get('id'), row.get('unit_usd'), row.get('total_usd'), row.get('credits'), _budget(row), row.get('status')]
                    for row in results if row.get('seconds') == seconds]))
                if len(groups) > 1:
                    lines.append('')
        else:
            lines.extend(_table(['Model', 'Per request USD', 'Total USD', 'Budget', 'Status'], [
                [row.get('id'), row.get('unit_usd'), row.get('total_usd'), _budget(row), row.get('status')] for row in results]))
            for row in results:
                if row.get('status') == 'estimated':
                    lines.append(_label(row['id']) + ' rates per million tokens: input $' +
                                 _label(row.get('input_usd_per_million_tokens')) + ', output $' +
                                 _label(row.get('output_usd_per_million_tokens')))
    elif kind == 'model_catalog':
        if all(row.get('type') == 'text' for row in results):
            lines.extend(_table(['Model', 'ZDR', 'TEE', 'Tools', 'Status'], [
                [row.get('id'), row.get('zero_data_retention'), row.get('tee'), row.get('tools'), row.get('status')] for row in results]))
        else:
            lines.extend(_table(['Model', 'Type', 'Configurations', 'Modes', 'Status'], [
                [row.get('id'), row.get('type'), row.get('configuration_count'), row.get('capabilities', row.get('protocols', [])), row.get('status')] for row in results]))
    elif kind == 'model_details':
        for row in results:
            lines.append(_label(row.get('id')) + ' · ' + _label(row.get('type')) + ' · ' + _label(row.get('status')))
            configs = row.get('configurations', [])
            if row.get('type') == 'text':
                for configuration in configs:
                    spec = configuration.get('dodo', {})
                    lines.append('Protocols  ' + _label(spec.get('protocols')))
                    lines.append('Context  ' + _label(spec.get('context_window')) + ' tokens · max output ' + _label(spec.get('max_output_tokens')))
                    lines.append('Tools  ' + _label(spec.get('tools')) + ' · zero retention ' + _label(spec.get('zero_data_retention')) + ' · TEE ' + _label(spec.get('tee')))
            else:
                lines.extend(_table(['Mode', 'Input', 'Resolution', 'Seconds', 'Audio default'], [
                    [item.get('capability'), item.get('input_kind'), item.get('resolution'),
                     [tier.get('duration_seconds') for tier in item.get('durations', []) if isinstance(tier, dict)],
                     item.get('parameters', {}).get('audio', {}).get('default')] for item in configs]))
                for number, item in enumerate(configs, 1):
                    params = item.get('parameters', {})
                    lines.append('Config ' + str(number) + ' aspect ratios  ' + _setting(params.get('aspect_ratio')))
                    lines.append('Config ' + str(number) + ' audio  ' + _setting(params.get('audio')))
                    lines.append('Config ' + str(number) + ' references  ' + _references(item))
    elif kind == 'privacy_claims':
        lines.extend(_table(['Model', 'Zero retention', 'TEE', 'Tools', 'Status'], [
            [row.get('id'), row.get('zero_data_retention'), row.get('tee'), row.get('tools'), row.get('status')] for row in results]))
        for row in results:
            lines.append('Protocols  ' + _label(row.get('protocols')))
            for key in ('scope', 'unverified'):
                if row.get(key):
                    lines.append(key.capitalize() + '  ' + _label(row[key]))
    else:
        raise RuntimeError('Unknown output kind')
    for row in results:
        reasons = row.get('reasons', [])
        if reasons:
            lines.append(_label(row.get('id')) + '  ' + '; '.join(_label(reason) for reason in reasons))
        if row.get('hint'):
            lines.append('Next  ' + _label(row['hint']))
    if payload.get('note'):
        lines.append(_label(payload['note']))
    lines.append('')
    lines.append('Source  ' + _label(payload.get('source')))
    lines.append('As of   ' + _label(payload.get('fetched_at')) + (' · explicit offline snapshot' if payload.get('offline') else ''))
    if not payload.get('complete', True):
        lines.append('Incomplete: some candidates could not be fully assessed.')
    return '\n'.join(lines)
