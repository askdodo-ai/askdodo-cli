"""Pure catalog inspection and conservative estimates; no network or job submission.

Field conventions and calculations adapted from AskDodo Skills' video_cost,
route_text and inspect_privacy, and the Seedance cost example. See project notices.
"""
from decimal import Decimal, InvalidOperation, localcontext


PRIVACY_NOTE = (
    'Published inference prompt/response claims only. Uploaded files, generated media, '
    'tools, account, billing, security and support records have separate retention '
    'boundaries. TEE does not establish end-to-end encryption or request attestation.'
)
ESTIMATE_NOTE = (
    'API catalog estimates only; no price lock or job submitted. Independent alternatives, '
    'not an aggregate purchase. One successful output per request; excludes retries, '
    'external tools and settlement rounding. Video excludes references and extras. '
    'Text uses uncached rates. Studio prices may differ.'
)
UNKNOWN = {'missing', 'ambiguous', 'quote_required', 'unknown', 'unsupported'}


def _money(value):
    if isinstance(value, bool) or not isinstance(value, (str, int, float, Decimal)):
        raise RuntimeError('Invalid published monetary amount')
    try:
        number = Decimal(str(value))
    except InvalidOperation as error:
        raise RuntimeError('Invalid published monetary amount') from error
    if not number.is_finite() or number < 0:
        raise RuntimeError('Published monetary amount must be finite and nonnegative')
    if len(number.as_tuple().digits) > 120 or not -60 <= number.as_tuple().exponent <= 60 or number.adjusted() > 60:
        raise RuntimeError('Published amount exceeds supported numeric precision')
    return number


def _number(value):
    result = format(value, 'f')
    return result.rstrip('0').rstrip('.') if '.' in result else result


def _usd(value):
    result = _number(value)
    whole, _, fraction = result.partition('.')
    return whole + '.' + fraction.ljust(2, '0')


def _type(row):
    if 'dodo' in row:
        return 'text'
    if any(field in row for field in ('capability', 'input_kind', 'resolution', 'durations')):
        return 'video'
    raise RuntimeError('Catalog row has no recognizable text or video metadata')


def _unknown(item, reason, status='quote_required'):
    item.update(status=status, reasons=[reason],
                hint='Inspect the current model documentation and obtain an explicit matching quote; no fallback price is used.')
    return item


def _privacy(row, args):
    spec = row.get('dodo')
    if not isinstance(spec, dict):
        raise RuntimeError('Text route dodo metadata must be an object')
    claims = {}
    reasons, uncertain = [], False
    for field, required in (('zero_data_retention', args.require_zdr), ('tee', args.require_tee)):
        raw = spec.get(field)
        if raw is not None and type(raw) is not bool:
            raise RuntimeError('Invalid privacy boolean: ' + field)
        claims[field] = raw if type(raw) is bool else 'unknown'
        if required and raw is not True:
            reasons.append(field + (' is not declared' if raw is None else ' is explicitly false'))
            uncertain = uncertain or raw is None
    claims.update(status='unknown' if uncertain else 'excluded' if reasons else 'eligible', reasons=reasons)
    return claims


def _failure(model, status, reason, seconds=None):
    item = dict(id=model, status=status, unit_usd=None, total_usd=None,
                credits=None, within_budget=None, reasons=[reason])
    if seconds is not None:
        item['seconds'] = seconds
    return item


def _priced(item, unit, count, budget):
    total = unit * count
    item.update(status='estimated', unit_usd=_usd(unit), total_usd=_usd(total),
                credits=_number(total * 100), within_budget=None if budget is None else total <= budget,
                reasons=[])
    if budget is not None:
        item['budget_remaining_usd'] = _usd(budget - total)
    return item


def _video(model, rows, args, seconds):
    item = _failure(model, 'quote_required', '', seconds)
    if not rows:
        return _unknown(item, 'Exact model ID is absent', 'missing')
    candidates = [r for r in rows if r.get('capability') == 't2v' and
                  r.get('input_kind') == 'text' and r.get('resolution') == args.resolution]
    if len(candidates) != 1:
        # Absent fields cannot prove a requested setting is unsupported.
        return _unknown(item, 'No unique exact ID+t2v+text+resolution configuration',
                        'ambiguous' if len(candidates) > 1 else 'quote_required')
    row = candidates[0]
    parameters = row.get('parameters')
    if not isinstance(parameters, dict):
        return _unknown(item, 'Missing parameter declarations')
    for key, expected in (('aspect_ratio', args.aspect_ratio), ('audio', args.audio)):
        parameter = parameters.get(key)
        if not isinstance(parameter, dict) or not isinstance(parameter.get('values'), list):
            return _unknown(item, 'Missing supported values: ' + key)
        values = parameter['values']
        expected_type = bool if key == 'audio' else str
        if any(type(value) is not expected_type for value in values):
            raise RuntimeError('Invalid supported parameter values: ' + key)
        if not any(type(value) is type(expected) and value == expected for value in values):
            return _unknown(item, 'Explicitly unsupported parameter: ' + key, 'unsupported')
        if type(parameter.get('default')) is not type(expected) or parameter.get('default') != expected:
            return _unknown(item, 'Requested ' + key + ' is not the published default; matching price is not established')
    limits = row.get('input_limits')
    if not isinstance(limits, dict):
        return _unknown(item, 'Missing input limits; no-reference eligibility unknown')
    for key in ('reference_image', 'reference_audio', 'reference_video'):
        limit = limits.get(key)
        if isinstance(limit, dict) and (limit.get('required') is True or limit.get('mode') == 'required' or
                                        (type(limit.get('min_count')) is int and limit['min_count'] > 0)):
            return _unknown(item, 'Required non-text input: ' + key, 'unsupported')
        if not isinstance(limit, dict) or limit.get('required') is not False:
            return _unknown(item, 'Reference input is not explicitly optional: ' + key)
    for key, limit in limits.items():
        if key == 'prompt' or not isinstance(limit, dict):
            continue
        count = limit.get('min_count', 0)
        if type(count) is not int or count < 0:
            raise RuntimeError('Invalid input min_count: ' + key)
        if limit.get('required') is True or limit.get('mode') == 'required' or count > 0:
            return _unknown(item, 'Required non-text input: ' + key, 'unsupported')
    pricing = row.get('pricing')
    if not isinstance(pricing, dict) or pricing.get('unit') != 'microUSD/video' or pricing.get('billing') != 'per_video_duration_tier':
        return _unknown(item, 'Missing or unsupported billing unit/method')
    durations = row.get('durations')
    if not isinstance(durations, list):
        return _unknown(item, 'Missing exact duration tiers; interpolation is disabled')
    if any(not isinstance(tier, dict) or type(tier.get('duration_seconds')) is not int or tier['duration_seconds'] <= 0 for tier in durations):
        raise RuntimeError('Invalid duration tiers')
    tiers = [tier for tier in durations if tier['duration_seconds'] == seconds]
    if len(tiers) != 1 or tiers[0].get('price_microusd') is None:
        return _unknown(item, 'No unique exact published duration price; interpolation is disabled')
    raw = _money(tiers[0]['price_microusd'])
    if raw != raw.to_integral_value():
        raise RuntimeError('Video microUSD must be a whole number')
    unit = raw / Decimal(10**6)
    if tiers[0].get('price_credits') is not None and _money(tiers[0]['price_credits']) != unit * 100:
        raise RuntimeError('Published video USD and credits disagree')
    item['source_conditions'] = dict(capability='t2v', input_kind='text', resolution=args.resolution,
                                     aspect_ratio=args.aspect_ratio, audio=args.audio,
                                     references='none', extras=[], price_microusd=_number(raw),
                                     billing=pricing['billing'], price_unit=pricing['unit'])
    return _priced(item, unit, args.clips, args.budget_usd)


def _text(model, rows, args):
    item = _failure(model, 'quote_required', '')
    if len(rows) != 1:
        return _unknown(item, 'Exact text route is absent or ambiguous', 'missing' if not rows else 'ambiguous')
    row = rows[0]
    privacy = _privacy(row, args)
    item.update(privacy)
    if privacy['status'] != 'eligible':
        return item
    spec = row['dodo']
    for field, need in (('context_window', args.input_tokens + args.output_tokens),
                        ('max_output_tokens', args.output_tokens)):
        ceiling = spec.get(field)
        if ceiling is None:
            return _unknown(item, 'Missing capacity declaration: ' + field)
        if type(ceiling) is not int or ceiling < 0:
            raise RuntimeError('Invalid text capacity: ' + field)
        if need > ceiling:
            return _unknown(item, 'Requested workload exceeds ' + field, 'unsupported')
    pricing = spec.get('price')
    if not isinstance(pricing, dict) or pricing.get('unit') != 'microUSD/1M_tokens':
        return _unknown(item, 'Missing or unsupported text price unit')
    if 'offpeak' in pricing or 'peak_hours' in pricing:
        return _unknown(item, 'Time-dependent rate requires matching conditions')
    if 'long_context' in pricing:
        tier = pricing['long_context']
        threshold = tier.get('threshold_tokens') if isinstance(tier, dict) else None
        if type(threshold) is not int or threshold <= 0 or args.input_tokens + args.output_tokens >= threshold:
            return _unknown(item, 'Possible long-context price tier requires matching conditions')
    if pricing.get('input') is None or pricing.get('output') is None:
        return _unknown(item, 'Missing input/output token price')
    inp, out = _money(pricing['input']), _money(pricing['output'])
    item.update(input_usd_per_million_tokens=_usd(inp / Decimal(10**6)),
                output_usd_per_million_tokens=_usd(out / Decimal(10**6)),
                price_version=pricing.get('price_version'), effective_at=pricing.get('effective_at'),
                catalog_revision=spec.get('catalog_revision'),
                context_window=spec['context_window'], max_output_tokens=spec['max_output_tokens'])
    unit = (inp * args.input_tokens + out * args.output_tokens) / Decimal(10**12)
    return _priced(item, unit, args.requests, args.budget_usd)


def _validate(args, rows):
    if not isinstance(rows, list) or any(not isinstance(row, dict) or not isinstance(row.get('id'), str) or not row['id'] for row in rows):
        raise RuntimeError('Catalog rows must be objects with nonempty string IDs')
    for row in rows:
        _type(row)
    if args.command not in ('models', 'show', 'price', 'compare', 'privacy'):
        raise ValueError('Unsupported command')
    if args.type not in ('text', 'video', 'all'):
        raise ValueError('Unsupported model type')
    if args.command in ('price', 'compare') and args.type == 'all':
        raise ValueError('Pricing requires a text or video type')
    if args.command != 'models' and not args.ids:
        raise ValueError('At least one exact model ID is required')
    if args.command in ('show', 'price', 'privacy') and len(args.ids) != 1:
        raise ValueError('This command requires exactly one model ID')
    if any(not isinstance(model, str) or not model for model in args.ids):
        raise ValueError('Model IDs must be nonempty strings')
    if args.type == 'video' and (args.require_zdr or args.require_tee):
        raise ValueError('Privacy requirements apply to text API routes only')
    for field in ('clips', 'requests'):
        if type(getattr(args, field)) is not int or getattr(args, field) <= 0:
            raise ValueError(field + ' must be a positive integer')
    for field in ('input_tokens', 'output_tokens'):
        if type(getattr(args, field)) is not int or getattr(args, field) < 0:
            raise ValueError(field + ' must be a nonnegative integer')
    if not args.seconds or any(type(value) is not int or value <= 0 for value in args.seconds):
        raise ValueError('seconds must be positive integers')
    if type(args.audio) is not bool:
        raise ValueError('audio must be on or off')
    for field in ('clips', 'requests', 'input_tokens', 'output_tokens'):
        if getattr(args, field) >= 10**30:
            raise ValueError(field + ' exceeds supported workload size')
    if args.budget_usd is not None:
        if not isinstance(args.budget_usd, Decimal) or not args.budget_usd.is_finite() or args.budget_usd < 0:
            raise ValueError('budget_usd must be finite and nonnegative')
        if len(args.budget_usd.as_tuple().digits) > 120 or not -60 <= args.budget_usd.as_tuple().exponent <= 60 or args.budget_usd.adjusted() > 60:
            raise ValueError('budget_usd exceeds supported numeric precision')


def _inspect(args, rows):
    results = []
    ids = list(dict.fromkeys(args.ids)) if args.ids else sorted({row['id'] for row in rows})
    search = (args.search or '').casefold()
    for model in ids:
        matches = [row for row in rows if row['id'] == model]
        if search and not any(search in (model + ' ' + str(row.get('name', ''))).casefold() for row in matches):
            continue
        if not matches:
            results.append(dict(id=model, status='missing', reasons=['Exact model ID is absent']))
            continue
        types = {_type(row) for row in matches}
        if len(types) != 1 or ('text' in types and len(matches) != 1):
            results.append(dict(id=model, status='ambiguous', reasons=['Exact ID has ambiguous catalog declarations']))
            continue
        kind = next(iter(types))
        item = dict(id=model, type=kind, name=matches[0].get('name', model),
                    configuration_count=len(matches), status='available', reasons=[])
        if kind == 'text':
            claims = _privacy(matches[0], args)
            item.update(claims)
            if claims['status'] == 'eligible' and args.command != 'privacy':
                item['status'] = 'available'
            item['protocols'] = matches[0]['dodo'].get('protocols', [])
            if not isinstance(item['protocols'], list) or any(not isinstance(protocol, str) for protocol in item['protocols']):
                raise RuntimeError('Invalid text route protocols')
            tools = matches[0]['dodo'].get('tools')
            if tools is not None and type(tools) is not bool:
                raise RuntimeError('Invalid text route tools claim')
            item['tools'] = tools if type(tools) is bool else 'unknown'
            if args.command == 'privacy':
                item.update(scope='inference prompts and responses', unverified=[
                    'end-to-end encryption', 'request attestation', 'uploaded file retention',
                    'tool data retention', 'account and billing record retention'])
                if 'unknown' in (item['zero_data_retention'], item['tee']) and item['status'] == 'eligible':
                    item.update(status='unknown', reasons=['One or more privacy claims are not declared'])
        else:
            item['capabilities'] = sorted({str(row['capability']) for row in matches if row.get('capability') is not None})
        if args.command == 'show':
            item['configurations'] = matches
        results.append(item)
    return results


def _evaluate(args, rows):
    _validate(args, rows)
    rows = [row for row in rows if args.type == 'all' or _type(row) == args.type]
    conditions = dict(type=args.type, require_zdr=args.require_zdr, require_tee=args.require_tee)
    if args.command in ('models', 'show', 'privacy'):
        conditions['search'] = args.search
        results = _inspect(args, rows)
        filtered = args.command == 'models' and (args.require_zdr or args.require_tee)
        excluded_count = sum(item['status'] == 'excluded' for item in results)
        unknown_count = sum(item['status'] in UNKNOWN for item in results)
        if filtered:
            results = [item for item in results if item['status'] == 'available']
        kind = {'models': 'model_catalog', 'show': 'model_details', 'privacy': 'privacy_claims'}[args.command]
        payload = dict(kind=kind, conditions=conditions, complete=bool(results) and not any(r['status'] in UNKNOWN for r in results), results=results)
        if filtered:
            payload.update(excluded_count=excluded_count, unknown_count=unknown_count)
            payload['complete'] = not unknown_count
        if args.command == 'privacy':
            payload['note'] = PRIVACY_NOTE
        code = 3 if not payload['complete'] else 0 if any(r['status'] in ('available', 'eligible') for r in results) else 4
        return payload, code
    seconds = list(dict.fromkeys(args.seconds))
    conditions['budget_usd'] = None if args.budget_usd is None else _usd(args.budget_usd)
    results = []
    ids = list(dict.fromkeys(args.ids))
    if args.type == 'video':
        conditions.update(capability='t2v', input_kind='text', resolution=args.resolution,
                          aspect_ratio=args.aspect_ratio, audio=args.audio, references='none', extras=[],
                          seconds=seconds[0] if len(seconds) == 1 else seconds, clips=args.clips)
        for duration in seconds:
            group = [_video(model, [r for r in rows if r['id'] == model], args, duration) for model in ids]
            group.sort(key=lambda item: (item['status'] != 'estimated', Decimal(item['total_usd']) if item['total_usd'] is not None else Decimal(0), item['id']))
            results.extend(group)
    else:
        conditions.update(input_tokens=args.input_tokens, output_tokens=args.output_tokens,
                          requests=args.requests, cache='uncached', external_tools='excluded')
        results = [_text(model, [r for r in rows if r['id'] == model], args) for model in ids]
        results.sort(key=lambda item: (item['status'] != 'estimated', Decimal(item['total_usd']) if item['total_usd'] is not None else Decimal(0), item['id']))
    complete = all(item['status'] not in UNKNOWN for item in results)
    payload = dict(kind='catalog_estimate', conditions=conditions, complete=complete, results=results, note=ESTIMATE_NOTE)
    # Each duration is an independent decision; do not let one feasible duration hide another's failure.
    groups = [[r for r in results if r.get('seconds') == duration] for duration in seconds] if args.type == 'video' else [results]
    viable = all(any(r['status'] == 'estimated' and r['within_budget'] is not False for r in group) for group in groups)
    return payload, 3 if not complete else 0 if viable else 4


def evaluate(args, rows):
    """Return a JSON-ready result and CLI exit status, without side effects.

    ValueError denotes invalid caller parameters; RuntimeError denotes malformed
    published catalog fields. Missing/ambiguous information remains in results.
    """
    # Bounded rates (120 digits / 60 decimal places) and workloads (<10**30)
    # fit exactly within this precision, including credits and budget differences.
    with localcontext() as context:
        context.prec = 256
        return _evaluate(args, rows)
