part of 'main.dart';

typedef _Registry = Map<String, P057ResultItemsItem>;
const _supplyTypes = {
  'SUPPLY_PURCHASE',
  'SUPPLY_SERVICE',
  'SUPPLY_RENTAL',
  'SUPPLY_RETURN',
};
int wholeCount(String text, int max) {
  final n = int.tryParse(text);
  if (n == null || n < 1 || n > max) {
    throw const GatewayError(422, 'INVALID_QUANTITY');
  }
  return n;
}

int purchaseTotal(int rate, int quantity, int deposit, int tax) {
  final value =
      BigInt.from(rate) * BigInt.from(quantity) +
      BigInt.from(deposit) +
      BigInt.from(tax);
  if (rate < 0 ||
      quantity < 1 ||
      deposit < 0 ||
      tax < 0 ||
      value <= BigInt.zero ||
      value > BigInt.from(9000000000000000)) {
    throw const GatewayError(422, 'INVALID_AMOUNT');
  }
  return value.toInt();
}

int _tax(String v) =>
    RegExp(r'^0([.]0{1,2})?$').hasMatch(v) ? 0 : inputMinor(v, 'NGN');

class _Proposal extends StatefulWidget {
  const _Proposal(
    this.log,
    this.action,
    this.label,
    this.make,
    this.done, {
    this.fields = const [],
    this.picks = const {},
    this.currency,
    this.needsDeadline = false,
    this.starts = false,
    this.period,
    super.key,
  });
  final CommandJournal log;
  final String action, label;
  final Json Function(Json) make;
  final VoidCallback done;
  final List<String> fields;
  final Map<String, List<String>> picks;
  final String? currency;
  final bool needsDeadline, starts;
  final (DateTime, DateTime)? period;
  @override
  State<_Proposal> createState() => _ProposalState();
}

class _ProposalState extends State<_Proposal> {
  final values = <String, String>{};
  DateTime? deadline, start, incurred;
  DateTimeRange? nights;
  String summary = '';
  Json? preview;
  void changed() => setState(() => preview = null);
  String? warning;
  void review() {
    try {
      if ([
            ...widget.fields,
            ...widget.picks.keys,
          ].any((k) => values[k]?.isNotEmpty != true) ||
          summary.length < 3) {
        throw const GatewayError(422, 'INCOMPLETE');
      }
      final now = DateTime.now();
      if (widget.needsDeadline &&
          (deadline == null ||
              !deadline!.isAfter(now) ||
              (_supplyTypes.contains(widget.action) &&
                  deadline!.difference(now) > const Duration(days: 30)))) {
        throw const GatewayError(422, 'DEADLINE');
      }
      if (widget.starts && (start == null || !start!.isAfter(deadline!))) {
        throw const GatewayError(422, 'START');
      }
      final body = widget.make({
        ...values,
        'deadline': ?deadline?.toUtc().toIso8601String(),
        if (incurred != null)
          'incurred_on': incurred!.toIso8601String().substring(0, 10),
        'starts_at': ?start?.toUtc().toIso8601String(),
        if (nights != null) ...{
          'start_date': nights!.start.toIso8601String().substring(0, 10),
          'end_date': nights!.end.toIso8601String().substring(0, 10),
        },
      });
      setState(() {
        preview = body;
        warning = null;
      });
    } catch (_) {
      setState(() => warning = 'Check the amounts, required fields and dates.');
    }
  }

  @override
  Widget build(BuildContext context) {
    final body = preview;
    final c = body?['currency'] ?? widget.currency,
        amount = body?['amount_minor'] ?? body?['rent_minor'];
    return ExpansionTile(
      title: Text(widget.label),
      maintainState: true,
      children: [
        for (final k in widget.fields)
          TextField(
            decoration: InputDecoration(labelText: title(k)),
            maxLength: 500,
            onChanged: (v) {
              values[k] = v.trim();
              changed();
            },
          ),
        for (final e in widget.picks.entries)
          _choose(title(e.key), {for (final v in e.value) v: title(v)}, (v) {
            values[e.key] = v;
            changed();
          }),
        if (widget.period case final period?)
          OutlinedButton.icon(
            icon: const Icon(Icons.calendar_today),
            label: Text(
              incurred == null
                  ? 'Choose date incurred'
                  : DateFormat.yMMMd().format(incurred!),
            ),
            onPressed: () async {
              final date = await showDatePicker(
                context: context,
                firstDate: period.$1,
                lastDate: period.$2,
                initialDate: incurred ?? period.$1,
              );
              if (date != null && mounted) {
                incurred = date;
                changed();
              }
            },
          ),
        if (widget.action == 'SHORTLET_RATE')
          OutlinedButton.icon(
            icon: const Icon(Icons.calendar_today_outlined),
            label: Text(
              nights == null
                  ? 'Choose dates, including last night'
                  : '${DateFormat.yMMMd().format(nights!.start)} – ${DateFormat.yMMMd().format(nights!.end)}',
            ),
            onPressed: () async {
              final today = DateTime.now().toUtc();
              final range = await showDateRangePicker(
                context: context,
                initialDateRange: nights,
                firstDate: DateTime(today.year, today.month, today.day),
                lastDate: DateTime(9999, 12, 31),
                helpText: 'Select nights including the last night',
              );
              if (range != null && mounted) {
                nights = range;
                changed();
              }
            },
          ),
        if (widget.needsDeadline)
          _LocalTime(
            widget.action == 'SUPPLY_SERVICE'
                ? 'Service completion deadline'
                : 'Approval deadline',
            deadline,
            (v) {
              deadline = v;
              changed();
            },
          ),
        if (widget.starts)
          _LocalTime('Rental starts after deadline', start, (v) {
            start = v;
            changed();
          }),
        TextField(
          decoration: const InputDecoration(labelText: 'Summary for the owner'),
          maxLength: 500,
          onChanged: (v) {
            summary = v.trim();
            changed();
          },
        ),
        if (warning != null) Text(warning!),
        OutlinedButton(onPressed: review, child: const Text('Review request')),
        if (body != null) ...[
          _ReviewValues(body, c),
          const Text(
            'This requests approval. Review the decision separately before submitting the action.',
          ),
          NativeDecision('Request approval', (key) async {
            final r = await widget.log.g.sdk.p019(
              key: key,
              body: P019Body({
                ...widget.log.scope,
                'action': widget.action,
                'payload': body,
                'summary': summary,
                if (amount != null) ...{'amount_minor': amount, 'currency': c},
              }),
            );
            if (r.mandate_id != widget.log.x.mandate_id ||
                r.mandate_source != widget.log.x.mandate_source ||
                r.action != widget.action) {
              throw const GatewayError(502, 'WRONG_REQUEST');
            }
          }, widget.done),
        ],
      ],
    );
  }
}

class _ReviewValues extends StatelessWidget {
  const _ReviewValues(this.data, this.currency);
  final Json data;
  final String? currency;
  @override
  Widget build(BuildContext context) => Column(
    children: [
      for (final pair in data.entries)
        if ([
              'conditions',
              'reason_codes',
              'evidence_refs',
            ].contains(pair.key) &&
            pair.value is List)
          for (final item in (pair.value as List).whereType<String>())
            _fact(
              title(pair.key),
              pair.key == 'reason_codes' ? title(item) : item,
            )
        else if (pair.value is String ||
            pair.value is int ||
            pair.value is bool)
          _fact(
            title(
              pair.key.replaceAll('_minor', '').replaceAll('_id', ' reference'),
            ),
            pair.key.endsWith('_minor') && currency != null && pair.value is int
                ? minorAmount(pair.value, currency!)
                : pair.value,
          ),
    ],
  );
}

bool approvedTerms(P020Result a, P167ResultItemsItem x, DateTime now) {
  if (a.mandate_id != x.mandate_id ||
      a.mandate_source != x.mandate_source ||
      a.payload is! Json ||
      a.state != 'APPROVED' ||
      a.digest.isEmpty) {
    return false;
  }
  final p = a.payload as Json;
  if (a.action.startsWith('SALE_') && p['intent'] != 'RECOMMENDATION') {
    return false;
  }
  if (p.isEmpty ||
      p.entries.any((e) {
        final v = e.value;
        if (a.action == 'TENANCY_NOTICE' &&
            e.key == 'evidence_refs' &&
            v is List) {
          return v.length != 1 || v.single is! String;
        }
        if (a.action == 'APPLICATION_DECIDE' &&
            ['reason_codes', 'conditions'].contains(e.key) &&
            v is List) {
          return v.isEmpty ||
              v.any((item) => item is! String || item.trim().isEmpty);
        }
        return v is! String && v is! int && v is! bool;
      })) {
    return false;
  }
  if (p.keys.any((k) => k.endsWith('_minor')) &&
      (!RegExp(r'^[A-Z]{3}$').hasMatch(a.currency ?? '') ||
          (p['amount_minor'] ?? p['rent_minor']) != a.amount_minor)) {
    return false;
  }
  if (_supplyTypes.contains(a.action)) {
    final until = DateTime.tryParse(p['deadline']?.toString() ?? '');
    if (until == null ||
        !until.isAfter(now) ||
        a.amount_minor == null ||
        p['currency'] != a.currency ||
        x.data['supply_version'] is! int ||
        x.supply_version < 1 ||
        p['source_version'] != x.supply_version ||
        p['listing_version'] is! int ||
        p['listing_id'] is! String) {
      return false;
    }
  }
  return true;
}

class _Approvals extends StatelessWidget {
  const _Approvals(this.log, this.actions, this.submit, this.done, {super.key});
  final CommandJournal log;
  final _Registry actions;
  final ValueChanged<P059Result> submit;
  final VoidCallback done;
  @override
  Widget build(BuildContext context) {
    final sdk = log.g.sdk;
    return ExpansionTile(
      title: const Text('Property approvals'),
      children: [
        Load(
          () => sdk.p018(query: P018Query({'mandate_id': log.x.mandate_id})),
          (list) => records(
            list.items
                .where(
                  (a) =>
                      a.mandate_source == log.x.mandate_source &&
                      a.mandate_id == log.x.mandate_id,
                )
                .map((summary) {
                  final path = {'approval_request_id': summary.id};
                  return ExpansionTile(
                    key: ValueKey(summary.id),
                    title: Text(summary.summary),
                    subtitle: Text(title(summary.state)),
                    children: [
                      Load(() => sdk.p020(path: P020Path(path)), (a) {
                        if (a.id != summary.id ||
                            a.digest != summary.digest ||
                            a.action != summary.action ||
                            a.mandate_id != log.x.mandate_id ||
                            a.mandate_source != log.x.mandate_source) {
                          return const Text(
                            'Refresh to check the latest decision.',
                          );
                        }
                        final rule = actions[a.action];
                        return Column(
                          children: [
                            _fact(title(a.action), title(a.state)),
                            if (a.amount_minor != null && a.currency != null)
                              Text(minorAmount(a.amount_minor!, a.currency!)),
                            if (['PENDING', 'REQUESTED'].contains(a.state))
                              _Reason(
                                'Cancel approval request',
                                (v, key) => sdk.p021(
                                  path: P021Path(path),
                                  key: key,
                                  body: P021Body({'reason': v}),
                                ),
                                done,
                              ),
                            if (a.state == 'APPROVED')
                              if (rule != null &&
                                  approvedTerms(a, log.x, DateTime.now()) &&
                                  (rule.required_fields ?? []).every(
                                    (a.payload as Json).containsKey,
                                  )) ...[
                                _ReviewValues(a.payload as Json, a.currency),
                                NativeDecision('Submit approved action', (
                                  key,
                                ) async {
                                  if (!approvedTerms(
                                    a,
                                    log.x,
                                    DateTime.now(),
                                  )) {
                                    throw const GatewayError(
                                      409,
                                      'REVIEW_AGAIN',
                                    );
                                  }
                                  final c = await log.perform(
                                    a.action,
                                    a.payload as Json,
                                    key,
                                    approval: a.id,
                                  );
                                  submit(c);
                                }, () {}),
                              ] else
                                const Text(
                                  'These terms are incomplete, no longer current or unavailable here. Review them with the owner.',
                                ),
                          ],
                        );
                      }),
                    ],
                  );
                }),
          ),
        ),
      ],
    );
  }
}

class _QuoteComparison extends StatelessWidget {
  const _QuoteComparison(this.sdk, this.query, this.id, this.actions);
  final Widget Function(P128ResultQuotesItem) actions;
  final ManagerClient sdk;
  final Json query;
  final String id;
  @override
  Widget build(BuildContext context) => ExpansionTile(
    title: const Text('Compare quotes'),
    children: [
      Load(
        () => sdk.p128(query: P128Query({...query, 'request_id': id})),
        (r) =>
            r.request_id != id ||
                r.mandate_id != query['mandate_id'] ||
                r.source.toUpperCase() != query['mandate_source']
            ? const Text('Check the request.')
            : records(
                r.quotes.map(
                  (q) => ExpansionTile(
                    title: Text(q.provider),
                    subtitle: Text(
                      q.amount_minor == null
                          ? 'Amount unavailable'
                          : minorAmount(q.amount_minor!, q.currency),
                    ),
                    children: [
                      Text(q.expired ? 'Expired' : title(q.status)),
                      Text(
                        q.scope.isNotEmpty
                            ? q.scope
                            : title(q.labour_material_breakdown),
                      ),
                      if (q.valid_until != null)
                        _fact('Valid until', when(q.valid_until!)),
                      if (q.earliest_start_at != null)
                        _fact('Earliest start', when(q.earliest_start_at!)),
                      _fact('Warranty days', q.warranty_days),
                      for (final f in q.flags ?? []) Text(title(f)),
                      actions(q),
                    ],
                  ),
                ),
              ),
      ),
    ],
  );
}

bool canReadVisitFeedback(P139Result receipt) {
  final command = receipt.source_command, provider = receipt.provider;
  return command.action == 'SUPPLY_SERVICE' &&
      command.state == 'COMMITTED' &&
      receipt.dispatch_state == 'ACCEPTED' &&
      provider != null &&
      provider.command_id == command.id &&
      provider.state == 'ACCEPTED';
}

bool canReviewVisit(P139Result receipt, P140Result feedback) =>
    canReadVisitFeedback(receipt) &&
    feedback.command_id == receipt.source_command.id &&
    feedback.request_id == receipt.provider?.id &&
    feedback.source_digest == receipt.source_command.digest &&
    feedback.can_review == true &&
    feedback.visit_state == 'COMPLETED' &&
    RegExp(r'^[a-f0-9]{64}$').hasMatch(feedback.report_digest ?? '');

class _Suppliers extends StatefulWidget {
  const _Suppliers(this.log, this.actions, this.done, {super.key});
  final CommandJournal log;
  final _Registry actions;
  final VoidCallback done;
  @override
  State<_Suppliers> createState() => _SuppliersState();
}

class _SuppliersState extends State<_Suppliers> {
  String tab = '', code = '', term = '', region = '', search = '';
  int revision = 0;
  P232Result? matches;
  ManagerClient get sdk => widget.log.g.sdk;
  Json get scope => widget.log.scope;
  bool can(String action) => widget.actions.containsKey(action);
  bool belongs(P139ResultSourceCommand c) =>
      widget.log.matches(c.data, c.action, c.command_key);
  final feedbackVersions = <String, int>{};
  Widget feedback(P139Result r, Json path) => Load(
    () => sdk.p140(path: P140Path(path)),
    (f) {
      if (f.command_id != r.source_command.id ||
          f.request_id != r.provider?.id ||
          f.source_digest != r.source_command.digest) {
        return const Text('Refresh the original service booking.');
      }
      Widget send(String kind, String label, [String? parent]) => _CommandForm(
        label,
        const ['detail'],
        {
          if (kind == 'COMPLAINT')
            'reason': [
              'QUALITY',
              'DELIVERY',
              'PAYMENT',
              'WARRANTY',
              'CONTRACT',
              'UNSAFE_WORK',
              'WORKMANSHIP',
              'FRAUD',
              'ABUSE',
              'PRIVACY',
              'REVIEW',
              'COUNTERFEIT',
            ],
          if (kind == 'REVIEW') 'quality': ['1', '2', '3', '4', '5'],
        },
        (v, key) async {
          if (v['detail'].toString().length < 10) {
            throw const GatewayError(422, 'MORE_DETAIL');
          }
          await sdk.p141(
            key: key,
            path: P141Path(path),
            body: P141Body({
              'kind': kind,
              'detail': v['detail'],
              'version': f.version,
              'report_digest': ?f.report_digest,
              'parent_id': ?parent,
              'reason': ?v['reason'],
              if (kind == 'REVIEW') ...{
                'independent': true,
                'dimensions': {'quality': int.parse(v['quality'])},
              },
            }),
          );
        },
        () => setState(
          () => feedbackVersions.update(
            f.command_id,
            (n) => n + 1,
            ifAbsent: () => 1,
          ),
        ),
        key: ValueKey(parent ?? kind),
      );
      return Column(
        children: [
          if (f.visit_state != null) _fact('Visit', title(f.visit_state!)),
          for (final i in f.items ?? []) ...[
            _fact(title(i.kind), title(i.state)),
            if (i.can_appeal == true) send('APPEAL', 'Appeal outcome', i.id),
          ],
          if (canReviewVisit(r, f))
            send('REVIEW', 'Submit my independent review'),
          send('COMPLAINT', 'Report a problem'),
        ],
      );
    },
    key: ValueKey((r.source_command.id, feedbackVersions[r.source_command.id])),
  );
  Widget receipt(P139Result summary) {
    final command = summary.source_command;
    if (!belongs(command)) return const SizedBox.shrink();
    final path = {'id': widget.log.x.mandate_id, 'command_id': command.id};
    return ExpansionTile(
      title: Text(title(command.action)),
      subtitle: Text('${when(command.created_at)} · ${title(command.state)}'),
      children: [
        Load(() => sdk.p139(path: P139Path(path)), (r) {
          final c = r.source_command, p = r.provider;
          final claim =
              r.remedy == 'CLAIM' &&
              c.action == 'SUPPLY_PURCHASE' &&
              p?.state == 'ACCEPTED' &&
              (p?.delivery_digest?.isNotEmpty ?? false);
          final release =
              r.remedy == 'RELEASE' &&
              ['SUPPLY_PURCHASE', 'SUPPLY_RENTAL'].contains(c.action) &&
              ['HELD', 'RESERVED'].contains(p?.state);
          if (c.id != command.id ||
              c.digest != command.digest ||
              !belongs(c) ||
              p != null && p.command_id != c.id) {
            return const Text(
              'Check this receipt against the original request.',
            );
          }
          final payload = c.payload is Json
              ? c.payload as Json
              : <String, dynamic>{};
          return Column(
            children: [
              _fact('Source', title(c.state)),
              _fact('Dispatch', title(r.dispatch_state ?? 'UNCONFIRMED')),
              if (p != null) _fact('Supplier', title(p.state)),
              if (payload['amount_minor'] is int &&
                  payload['currency'] == 'NGN')
                _fact(
                  c.action == 'SUPPLY_SERVICE'
                      ? 'Approved budget'
                      : 'Approved amount',
                  minorAmount(payload['amount_minor'], 'NGN'),
                ),
              if (c.action == 'SUPPLY_RENTAL' && p?.state == 'HELD')
                const Text(
                  'This hold reserves the equipment. Payment and collection still need confirmation from the principal.',
                ),
              if (c.action == 'SUPPLY_RENTAL' && p?.state == 'CANCELLED')
                const Text(
                  'The equipment hold was cancelled. No collection is due.',
                ),
              if (c.state != 'COMMITTED') const Text(commandPending),
              if (c.state == 'COMMITTED' &&
                  p != null &&
                  r.dispatch_state == 'ACCEPTED' &&
                  (claim || release) &&
                  (r.source_version ?? 0) > 0 &&
                  p.version > 0 &&
                  can('SUPPLY_RETURN') &&
                  payload['listing_id'] is String &&
                  payload['listing_version'] is int)
                _Proposal(
                  widget.log,
                  'SUPPLY_RETURN',
                  claim
                      ? 'Request return or repair'
                      : 'Request release of this hold',
                  (v) => {
                    'original_command_id': c.id,
                    'source_version': r.source_version,
                    'listing_id': payload['listing_id'],
                    'listing_version': p.version,
                    'amount_minor': 0,
                    'currency': 'NGN',
                    'scope': v['scope'],
                    'deadline': v['deadline'],
                    'unit_id': ?payload['unit_id'],
                    if (claim) ...{
                      'claim_kind': v['remedy'],
                      'delivery_digest': p.delivery_digest,
                    },
                  },
                  widget.done,
                  fields: const ['scope'],
                  picks: {
                    if (claim)
                      'remedy': [
                        'RETURN',
                        if ((p.warranty_days ?? 0) > 0) 'WARRANTY',
                      ],
                  },
                  needsDeadline: true,
                ),
              if (c.action == 'SUPPLY_SERVICE')
                if (canReadVisitFeedback(r))
                  feedback(r, path)
                else
                  const Text(
                    'Feedback opens after a confirmed booking. A request alone does not authorise entry.',
                  ),
            ],
          );
        }),
      ],
    );
  }

  Widget offer(Json a, int version, String kind) {
    final terms = a['terms'] is Json ? a['terms'] as Json : <String, dynamic>{};
    final propertyTypes = (a['property_type'] as List? ?? [])
        .whereType<String>()
        .toList();
    final price = terms['rate_minor'], deposit = terms['deposit_minor'] ?? 0;
    if (a['id'] is! String || a['version'] is! int || version < 1) {
      return const SizedBox.shrink();
    }
    final base = {
      'source_version': version,
      'listing_id': a['id'],
      'listing_version': a['version'],
      'currency': 'NGN',
    };
    return ExpansionTile(
      key: ValueKey(a['id']),
      title: Text(a['title'] ?? a['scope'] ?? a['name'] ?? title(kind)),
      subtitle: Text(a['description'] ?? a['region'] ?? ''),
      children: [
        if (kind == 'GOODS' && a['currency'] == 'NGN' && a['unit'] is String)
          for (final sku in (a['variants'] as List? ?? []).whereType<Json>())
            if (sku['price_minor'] is int && sku['id'] is String) ...[
              _fact(
                sku['label'] ?? 'Option',
                "${minorAmount(sku['price_minor'], 'NGN')} per ${a['unit']}",
              ),
              if (sku['in_stock'] == true && can('SUPPLY_PURCHASE'))
                _Proposal(
                  widget.log,
                  'SUPPLY_PURCHASE',
                  'Request purchase',
                  (v) {
                    final quantity = wholeCount(v['quantity'], 9999),
                        tax = _tax(v['quoted_tax_ngn']);
                    return {
                      ...base,
                      'variant_id': sku['id'],
                      'unit': a['unit'],
                      'quantity': quantity.toString(),
                      'amount_minor': purchaseTotal(
                        sku['price_minor'],
                        quantity,
                        0,
                        tax,
                      ),
                      'goods_tax_minor': tax,
                      'deadline': v['deadline'],
                    };
                  },
                  widget.done,
                  fields: const ['quantity', 'quoted_tax_ngn'],
                  needsDeadline: true,
                  key: ValueKey(sku['id']),
                )
              else
                const Text('Unavailable'),
            ],
        if (kind == 'RENTAL' &&
            terms['currency'] == 'NGN' &&
            price is int &&
            deposit is int &&
            can('SUPPLY_RENTAL')) ...[
          _fact(
            'Rate per ${title(terms["rate_unit"])}',
            minorAmount(price, 'NGN'),
          ),
          _fact('Deposit', minorAmount(deposit, 'NGN')),
          _Proposal(
            widget.log,
            'SUPPLY_RENTAL',
            'Request equipment',
            (v) {
              final count = wholeCount(
                    v['duration_units'],
                    terms['maximum_units'] ?? 8760,
                  ),
                  tax = _tax(v['quoted_tax_ngn']);
              if (count < (terms['minimum_units'] ?? 1)) {
                throw const GatewayError(422, 'DURATION');
              }
              return {
                ...base,
                'amount_minor': purchaseTotal(price, count, deposit, tax),
                'rental_deposit_minor': deposit,
                'rental_tax_minor': tax,
                'starts_at': v['starts_at'],
                'duration_units': count,
                'deadline': v['deadline'],
              };
            },
            widget.done,
            fields: const ['duration_units', 'quoted_tax_ngn'],
            needsDeadline: true,
            starts: true,
          ),
        ],
        if (kind == 'SERVICE') ...[
          if (a['name'] is String) _fact('Service', a['name']),
          if (a['price_model'] == 'QUOTE_ONLY')
            const Text('Price by quotation')
          else if (a['rate_minor'] is int && a['currency'] is String)
            _fact(
              title(a['price_model'] ?? 'RATE'),
              minorAmount(a['rate_minor'], a['currency']),
            ),
          if (a['service_areas'] is List)
            _fact('Service areas', (a['service_areas'] as List).join(' · ')),
          for (final k in [
            'materials',
            'exclusions',
            'booking_conditions',
            'warranty_terms',
            'duration_minutes',
            'crew_size',
            'capacity',
          ])
            if (a[k] != null && a[k] != '') _fact(title(k), a[k]),
          const Text(
            'The principal must approve the request and accept the quote separately. Entry still needs permission.',
          ),
        ],
        if (kind == 'SERVICE' &&
            a['mode'] == 'QUOTE' &&
            a['currency'] == 'NGN' &&
            can('SUPPLY_SERVICE'))
          _Proposal(
            widget.log,
            'SUPPLY_SERVICE',
            'Request service',
            (v) => {
              ...base,
              'amount_minor': inputMinor(v['budget_ngn'], 'NGN'),
              'scope': v['scope'],
              'region': region,
              'property_type': v['property_type'],
              'deadline': v['deadline'],
            },
            widget.done,
            fields: [
              'scope',
              if (propertyTypes.isEmpty) 'property_type',
              'budget_ngn',
            ],
            picks: {
              if (propertyTypes.isNotEmpty) 'property_type': propertyTypes,
            },
            needsDeadline: true,
          ),
      ],
    );
  }

  final pages = <String>[];
  Widget paged(Widget list, String? next) => Column(
    children: [
      list,
      Wrap(
        children: [
          if (pages.isNotEmpty)
            OutlinedButton(
              onPressed: () => setState(() {
                pages.removeLast();
                revision++;
              }),
              child: const Text("Previous offers"),
            ),
          if (next != null && !pages.contains(next))
            OutlinedButton(
              onPressed: () => setState(() {
                pages.add(next);
                revision++;
              }),
              child: const Text("More offers"),
            ),
        ],
      ),
    ],
  );
  Widget directory() {
    final query = {
      ...scope,
      if (pages.isNotEmpty) 'cursor': pages.last,
      'region': region,
      if (search.isNotEmpty) 'q': search,
    };
    if (tab == 'Artisans') {
      return Column(
        children: [
          Load(
            () => sdk.p022(
              query: P022Query({
                ...scope,
                'region': region,
                'trade': search.toUpperCase(),
              }),
            ),
            (d) => d.mandate_id != widget.log.x.mandate_id
                ? const Text('Check the assignment.')
                : records(
                    d.items.map(
                      (a) => ExpansionTile(
                        title: Text(a.display_name),
                        subtitle: Text(
                          [
                            ...a.trades.map(title),
                            title(a.availability),
                          ].join(' · '),
                        ),
                        children: [
                          _fact('Regions', a.regions.join(' · ')),
                          _fact(
                            'Skills',
                            a.skills
                                .map((s) => title(s.replaceAll('-', ' ')))
                                .join(' · '),
                          ),
                          if (a.fee_currency != null &&
                              a.callout_fee_minor != null)
                            _fact(
                              'Call-out fee',
                              minorAmount(
                                a.callout_fee_minor!,
                                a.fee_currency!,
                              ),
                            ),
                          _fact('Completed jobs', a.completed_jobs),
                          _fact('Rework requests', a.rework_jobs),
                        ],
                      ),
                    ),
                  ),
          ),
          NativeDecision('Compare matches', (key) async {
            final r = await sdk.p232(
              key: key,
              body: P232Body({
                ...scope,
                'region': region,
                'trade': search.toUpperCase(),
              }),
            );
            if (r.mandate_id != widget.log.x.mandate_id || r.auto_commit) {
              throw const GatewayError(409, 'REVIEW_AGAIN');
            }
            matches = r;
          }, () => setState(() {})),
          if (matches != null)
            const Text('Suggestions only. No work has been assigned.'),
          if (matches != null)
            for (final a in matches!.suggestions)
              ExpansionTile(
                title: Text(a.display_name),
                subtitle: Text('Match score · ${a.score}'),
                children: [
                  for (final f in a.factors ?? [])
                    _fact(title(f.name), f.detail),
                ],
              ),
        ],
      );
    }
    if (tab == 'Vendors') {
      return Load(
        () => sdk.p261(query: P261Query(query)),
        (d) => d.mandate_id != widget.log.x.mandate_id
            ? const Text('Check the assignment.')
            : paged(
                records(
                  d.items.map(
                    (a) => ListTile(
                      title: Text(a.title),
                      subtitle: Text(a.region),
                    ),
                  ),
                ),
                d.next_cursor,
              ),
      );
    }
    final kind = tab == 'Materials'
        ? 'GOODS'
        : tab == 'Services'
        ? 'SERVICE'
        : 'RENTAL';
    return Load(
      () => sdk.p259(query: P259Query({...query, 'kind': kind})),
      (d) => d.kind != kind || d.mandate_id != widget.log.x.mandate_id
          ? const Text('Check the selected offer.')
          : paged(
              records(
                d.items.map((a) => offer(a.data, d.source_version, kind)),
              ),
              d.next_cursor,
            ),
    );
  }

  Future<List<P139Result>> orders() async {
    final data = switch (tab) {
      'Orders' => (await sdk.p148(query: P148Query(scope))).data,
      'Rentals' => (await sdk.p238(query: P238Query(scope))).data,
      'Warranties' => (await sdk.p268(query: P268Query(scope))).data,
      _ => throw const GatewayError(400, 'INVALID_LIST'),
    };
    return (data['items'] as List)
        .cast<Json>()
        .map(P139Result.new)
        .where((r) => belongs(r.source_command))
        .toList();
  }

  @override
  Widget build(BuildContext context) {
    final modes = [
      if (can('MAINTENANCE_CREATE') || can('MAINTENANCE_QUOTE_REQUEST'))
        'Artisans',
      if (_supplyTypes.any(can)) ...[
        'Vendors',
        'Materials',
        'Equipment',
        'Services',
        'Orders',
        'Rentals',
        'Warranties',
      ],
    ];
    if (modes.isEmpty) return const SizedBox.shrink();
    return ExpansionTile(
      title: const Text('Suppliers and trades'),
      children: [
        Wrap(
          spacing: 5,
          children: [
            for (final mode in modes)
              ChoiceChip(
                label: Text(mode),
                selected: tab == mode,
                onSelected: (_) => setState(() {
                  tab = mode;
                  pages.clear();
                  region = code = term = search = '';
                  matches = null;
                  revision++;
                }),
              ),
          ],
        ),
        if (['Orders', 'Rentals', 'Warranties'].contains(tab))
          Load(
            key: ValueKey(tab),
            orders,
            (items) => records(items.map(receipt)),
          )
        else if (tab.isNotEmpty) ...[
          TextField(
            key: ValueKey('region.$tab'),
            decoration: const InputDecoration(
              labelText: 'Region code',
              hintText: 'NG-LA',
            ),
            onChanged: (v) => code = v.trim().toUpperCase(),
          ),
          TextField(
            key: ValueKey('term.$tab'),
            decoration: InputDecoration(
              labelText: tab == 'Artisans' ? 'Trade' : 'Search',
            ),
            onChanged: (v) => term = v.trim(),
          ),
          OutlinedButton(
            onPressed: () {
              if (code.length < 2 || tab == 'Artisans' && term.isEmpty) {
                ScaffoldMessenger.of(context).showSnackBar(
                  const SnackBar(
                    content: Text('Enter a region and the trade you need.'),
                  ),
                );
                return;
              }
              setState(() {
                region = code;
                search = term;
                pages.clear();
                matches = null;
                revision++;
              });
            },
            child: Text('Search ${tab.toLowerCase()}'),
          ),
          if (region.isNotEmpty)
            KeyedSubtree(key: ValueKey(revision), child: directory()),
        ],
      ],
    );
  }
}

Json billedItem(Json budget, Json values) {
  final day = values['incurred_on'];
  final amount = inputMinor(values['amount'], budget['currency']);
  if (day is! String ||
      DateTime.tryParse(day) == null ||
      day.compareTo(budget['period_start']) < 0 ||
      day.compareTo(budget['period_end']) > 0 ||
      amount <= 0 ||
      budget['status'] != 'APPROVED' ||
      !(budget['categories'] as List).whereType<Json>().any(
        (v) => v['category'] == values['category'],
      )) {
    throw const GatewayError(422, 'INVALID_BUDGET_ITEM');
  }
  return {
    'budget_id': budget['id'],
    'budget_version': budget['version'],
    'category': values['category'],
    'item_type': 'BILLED',
    'currency': budget['currency'],
    'amount_minor': amount,
    'description': values['description'],
    'incurred_on': day,
  };
}
