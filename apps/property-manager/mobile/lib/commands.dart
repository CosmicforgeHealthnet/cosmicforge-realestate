part of 'main.dart';

bool commandFinal(String state) =>
    const {'DENIED', 'COMMITTED', 'CONFLICT'}.contains(state);
const commandPending =
    'The source has not confirmed this action. Check the original request before trying again.';
final _sending = <String>{};

/// One outstanding command per actor, property mandate and action. The slot
/// survives termination. Only the original key is retained in secure storage.
class CommandJournal {
  CommandJournal(this.g, this.user, this.x);
  final Gateway g;
  final String user;
  final P167ResultItemsItem x;
  Json get scope => {
    'mandate_id': x.mandate_id,
    'mandate_source': x.mandate_source,
  };
  String slot(String action) =>
      '${g.storageKey}.cmd.$user.${x.mandate_source}.${x.mandate_id}.$action';
  bool matches(Json c, String action, String key) =>
      c['command_key'] == key &&
      c['actor_account_id'] == user &&
      c['action'] == action &&
      c['mandate_source'] == x.mandate_source &&
      c['mandate_id'] == x.mandate_id &&
      c['property_id'] == x.property_id;
  Future<P059Result> verified(Json receipt, String action, String key) async {
    if (!matches(receipt, action, key) ||
        receipt['id'] is! String ||
        receipt['state'] is! String) {
      throw const GatewayError(502, 'UNVERIFIED_RECEIPT');
    }
    final c = P059Result(receipt);
    if (commandFinal(c.state) &&
        await g.storage.read(key: slot(action)) == key) {
      await g.storage.delete(key: slot(action));
    }
    return c;
  }

  Future<P059Result> check(String action, String key, String id) async {
    final read = await g.sdk.p060(path: P060Path({'command_id': id}));
    if (read.id != id) throw const GatewayError(502, 'UNVERIFIED_RECEIPT');
    return verified(read.data, action, key);
  }

  Future<P059Result> perform(
    String action,
    Json payload,
    String key, {
    String? approval,
  }) async {
    if (_supplyTypes.contains(action) &&
        (approval == null || approval.isEmpty)) {
      throw const GatewayError(409, 'APPROVAL_REQUIRED');
    }
    final name = slot(action);
    if (!_sending.add(name)) {
      throw const GatewayError(409, 'COMMAND_IN_PROGRESS');
    }
    try {
      final saved = await g.storage.read(key: name);
      if (saved != null) {
        final r = await g.sdk.p058(query: P058Query({'command_key': saved}));
        for (final c in r.items) {
          if (c.command_key == saved) {
            if (!matches(c.data, action, saved)) {
              throw const GatewayError(502, 'UNVERIFIED_RECEIPT');
            }
            return await check(action, saved, c.id);
          }
        }
      }
      final original = saved ?? key;
      if (saved == null) await g.storage.write(key: name, value: original);
      try {
        final path = {'id': x.mandate_id},
            body = {
              'mandate_source': x.mandate_source,
              'approval_request_id': approval,
              'payload': payload,
            };
        final data = switch (action) {
          'SUPPLY_PURCHASE' => (await g.sdk.p135(
            path: P135Path(path),
            key: original,
            body: P135Body(body),
          )).data,
          'SUPPLY_RENTAL' => (await g.sdk.p136(
            path: P136Path(path),
            key: original,
            body: P136Body(body),
          )).data,
          'SUPPLY_RETURN' => (await g.sdk.p137(
            path: P137Path(path),
            key: original,
            body: P137Body(body),
          )).data,
          'SUPPLY_SERVICE' => (await g.sdk.p138(
            path: P138Path(path),
            key: original,
            body: P138Body(body),
          )).data,
          _ => (await g.sdk.p059(
            body: P059Body({
              ...scope,
              'payload': payload,
              'action': action,
              'approval_request_id': ?approval,
            }),
            key: original,
          )).data,
        };
        return await verified(data, action, original);
      } on GatewayError catch (e) {
        if (saved == null &&
            const {400, 401, 403, 404, 422}.contains(e.status)) {
          await g.storage.delete(key: name);
        }
        rethrow;
      }
    } finally {
      _sending.remove(name);
    }
  }
}

Json viewingWindow(Json v, {required bool owner, bool reschedule = false}) {
  final start = DateTime.parse(v['scheduled_for']).toUtc();
  if (!start.isAfter(DateTime.now())) {
    throw const GatewayError(422, 'FUTURE_TIME_REQUIRED');
  }
  final places = int.tryParse(v['capacity']?.toString() ?? '');
  if (owner && !reschedule && (places == null || places < 1 || places > 20)) {
    throw const GatewayError(422, 'CAPACITY_REQUIRED');
  }
  return {
    'starts_at': start.toIso8601String(),
    'ends_at': start.add(const Duration(hours: 1)).toIso8601String(),
    if (!reschedule && owner) ...{'capacity': places, 'mode': 'PHYSICAL'},
    if (!reschedule && !owner) ...{
      'kind': v['kind'],
      'prospect_reference': v['prospect_reference'],
    },
  };
}

const saleNext = {
  'OFFER_ACCEPTED': 'DUE_DILIGENCE',
  'DUE_DILIGENCE': 'CONTRACTING',
  'CONTRACTING': 'CONDITIONS_PENDING',
  'CONDITIONS_PENDING': 'CLOSING',
  'CLOSING': 'COMPLETED',
};
Json offerAdvice(Json r, String decision, String? counter, DateTime now) {
  final amount = r['amount_minor'];
  if (!['ACCEPT', 'DECLINE', 'COUNTER'].contains(decision) ||
      r['record'] != 'OFFER' ||
      r['status'] != 'SUBMITTED' ||
      amount is! int ||
      amount <= 0 ||
      r['version'] is! int ||
      r['offer_version'] is! int ||
      r['sale_id'] is! String ||
      r['id'] is! String ||
      r['currency'] is! String ||
      DateTime.tryParse(r['expires_at'] ?? '')?.isAfter(now) != true) {
    throw const GatewayError(409, 'OFFER_CHANGED');
  }
  return {
    'sale_id': r['sale_id'],
    'version': r['version'],
    'intent': 'RECOMMENDATION',
    'offer_id': r['id'],
    'offer_version': r['offer_version'],
    'decision': decision,
    'amount_minor': decision == 'COUNTER'
        ? inputMinor(counter ?? '', r['currency'])
        : amount,
    'offered_minor': amount,
    'currency': r['currency'],
  };
}

Iterable<Json> hotelRows(dynamic entries) =>
    entries is List ? entries.whereType<Json>() : const <Json>[];
String folioRoom(Json record, Json folio) {
  for (final stay in hotelRows(record['active_stays'])) {
    if (stay['stay_id'] == folio['stay_id']) return stay['room'] as String;
  }
  final ref = folio['id'] as String;
  return ref.length > 8 ? ref.substring(ref.length - 8) : ref;
}

class PropertyWork extends StatefulWidget {
  const PropertyWork(this.g, this.user, this.x, {super.key});
  final Gateway g;
  final String user;
  final P167ResultItemsItem x;
  @override
  State<PropertyWork> createState() => _PropertyWorkState();
}

class _PropertyWorkState extends State<PropertyWork> {
  late final log = CommandJournal(widget.g, widget.user, widget.x);
  ManagerClient get sdk => widget.g.sdk;
  P059Result? last;
  int refresh = 0;
  String section = '';
  Json filters = {};
  String occupation = '', region = '', language = '';
  final positions = <String>[];
  bool get owner => widget.x.mandate_source == 'OWNER';
  Future<Json> read(String s) async {
    final q = {
      ...log.scope,
      if (s != 'Room status' && s != 'Supply handovers') 'limit': 25,
      if (positions.isNotEmpty) 'cursor': positions.last,
    };
    final result = switch (s) {
      'Listings' => (await sdk.p126(query: P126Query(q))).data,
      'Viewings' => (await sdk.p267(query: P267Query(q))).data,
      'Applications' => (await sdk.p012(query: P012Query(q))).data,
      'Tenancies' => (await sdk.p260(query: P260Query(q))).data,
      'Deposits' => (await sdk.p061(query: P061Query(q))).data,
      'Rent' => (await sdk.p237(query: P237Query(q))).data,
      'Repairs' => (await sdk.p127(query: P127Query(q))).data,
      'Work orders' => (await sdk.p127(
        query: P127Query({...q, 'record_kind': 'WORK_ORDER'}),
      )).data,
      'Land' => (await sdk.p125(query: P125Query(q))).data,
      'Commercial' => (await sdk.p045(query: P045Query(q))).data,
      'Service charges' => (await sdk.p045(
        query: P045Query({...q, 'section': 'BUDGETS'}),
      )).data,
      'Sales' => (await sdk.p247(query: P247Query(q))).data,
      'Buyer offers' => (await sdk.p247(
        query: P247Query({...q, 'section': 'OFFERS'}),
      )).data,
      'Visits' => (await sdk.p183(query: P183Query(q))).data,
      'Reservations' => (await sdk.p246(query: P246Query(q))).data,
      'Room status' => (await sdk.p246(
        query: P246Query({...q, 'room_view': 'ROOMS'}),
      )).data,
      'Guest requests' => (await sdk.p107(query: P107Query(q))).data,
      'Housekeeping' => (await sdk.p113(query: P113Query(q))).data,
      'Night audits' => (await sdk.p145(query: P145Query(q))).data,
      'Supply handovers' => (await sdk.p258(query: P258Query(q))).data,
      _ => throw const GatewayError(400, 'UNSUPPORTED'),
    };
    if (result['mandate_source'] != widget.x.mandate_source ||
        result['mandate_id'] != widget.x.mandate_id ||
        result['property_id'] != widget.x.property_id) {
      throw const GatewayError(403, 'WRONG_PROPERTY');
    }
    return result;
  }

  void updated() {
    if (mounted) {
      setState(() {
        positions.clear();
        refresh++;
      });
    }
  }

  Widget receipt(P059Result c) => Card(
    child: Column(
      children: [
        ListTile(
          title: Text(title(c.action)),
          subtitle: SelectableText('${title(c.state)} · ${c.id}'),
        ),
        if (!commandFinal(c.state)) const Text(commandPending),
        if (c.state == 'COMMITTED') ...[
          if (c.action.startsWith('SALE_') &&
              c.result is Json &&
              (c.result as Json)['state'] == 'RECOMMENDATION_RECORDED')
            const Text(
              'Recommendation recorded. The owner makes the sale decision.',
            ),
          if (c.action == 'ACCESS_KEY_TRANSFER')
            const Text(
              'Approval recorded. Return to Keys to confirm physical transfer.',
            ),
          if (c.action == 'ACCESS_ISSUE')
            const Text(
              'Request recorded. The owner still needs to approve access.',
            ),
          if (c.action == 'HOTEL_FOLIO_RECOMMEND')
            const Text('Sent for organisation review. No charges changed.'),
          if (c.action == 'INSURANCE_INCIDENT')
            const Text(
              'Incident recorded. The owner must contact the insurer separately.',
            ),
        ],
        if (c.state == 'CONFLICT')
          const Text('Read the updated record before deciding again.'),
        if (c.state == 'DENIED')
          Text(title(c.reason_code ?? 'Authority declined')),
        if (!commandFinal(c.state))
          NativeDecision('Check original request', (_) async {
            last = await log.check(c.action, c.command_key, c.id);
          }, updated),
      ],
    ),
  );
  @override
  Widget build(BuildContext context) => ExpansionTile(
    title: const Text('Manage this property'),
    children: [
      if (last != null) receipt(last!),
      Load(
        () => sdk.p057(query: P057Query(log.scope)),
        (registry) {
          final actions = {for (final a in registry.items) a.action: a};
          bool has(String group) => registry.items.any(
            (a) => a.category == group || a.action.startsWith('${group}_'),
          );
          const paths = {
            'Listings': 'listings',
            'Viewings': 'viewings',
            'Applications': 'applications',
            'Tenancies': 'tenancies',
            'Rent': 'rent-obligations',
            'Deposits': 'deposit-obligations',
            'Repairs': 'maintenance',
            'Work orders': 'maintenance',
            'Land': 'land',
            'Commercial': 'commercial',
            'Sales': 'sales',
            'Visits': 'professional-appointments',
            'Reservations': 'reservations',
            'Guest requests': 'guest-requests',
            'Housekeeping': 'housekeeping-tasks',
            'Night audits': 'night-audits',
            'Supply handovers': 'supply-handovers',
          };
          bool visible(String name, String group) =>
              registry.record_views != null && paths.containsKey(name)
              ? registry.record_views!.contains(paths[name])
              : has(group);
          final sections = {
            'Listings': 'LISTING',
            'Viewings': 'VIEWING',
            'Applications': 'APPLICATION',
            'Tenancies': 'TENANCY',
            'Rent': 'TENANCY',
            'Deposits': 'TENANCY',
            'Repairs': 'MAINTENANCE',
            if (!owner) 'Work orders': 'MAINTENANCE',
            'Land': 'LAND',
            'Commercial': 'COMMERCIAL',
            if (owner && actions.containsKey('COMMERCIAL_SERVICE_CHARGE'))
              'Service charges': 'COMMERCIAL',
            if (owner) 'Sales': 'SALE',
            if (owner && actions.containsKey('SALE_OFFER'))
              'Buyer offers': 'SALE',
            'Visits': 'PROFESSIONAL',
            'Reservations': owner ? 'SHORTLET' : 'HOTEL',
            if (!owner && actions.containsKey('HOTEL_ROOM_STATUS'))
              'Room status': 'HOTEL',
            'Guest requests': 'HOTEL',
            'Housekeeping': 'HOTEL',
            'Night audits': 'HOTEL',
            'Supply handovers': 'SUPPLY',
          };
          Widget action(
            String code,
            String name,
            Json base, {
            List<String> fields = const [],
            Map<String, List<String>> picks = const {},
            bool schedule = false,
            Json Function(Json)? encode,
          }) {
            final rule = actions[code];
            if (rule == null || rule.approval == 'ALWAYS') {
              return const SizedBox.shrink();
            }
            return _CommandForm(
              name,
              fields,
              picks,
              (values, key) async {
                last = await log.perform(code, {
                  ...base,
                  ...(encode?.call(values) ?? values),
                }, key);
              },
              updated,
              scheduled: schedule,
              key: ValueKey('$code.$name.${base.values.join(".")}.$refresh'),
            );
          }

          Widget row(Json r) {
            final id = r['id'];
            final version = r['version'];
            final criteria = applicationCriteria(r);
            final options = applicationDecisions(r, owner);
            final next = saleNext[r['status']];
            final state = r['status'] ?? r['state'];
            return ExpansionTile(
              key: ValueKey('$section.$id'),
              title: Text(
                (r['title'] ??
                        r['name'] ??
                        r['tenant_display_name'] ??
                        r['professional_label'] ??
                        r['kind'] ??
                        section)
                    .toString(),
              ),
              subtitle: Text(title(state?.toString() ?? 'Record')),
              children: [
                if (id is String) SelectableText(id),
                if (const {
                  'Deposits',
                  'Rent',
                  'Housekeeping',
                  'Supply handovers',
                }.contains(section))
                  SourceReceipt(r),
                if (owner && section == 'Listings') ListingSummary(r),
                if (owner && (section == 'Land' || section == 'Commercial'))
                  EstateTerms(r),
                for (final k in [
                  'description',
                  'scope',
                  'start_date',
                  'end_date',
                  'due_date',
                  'last_payment_status',
                  'request',
                  'business_date',
                  'check_in',
                  'check_out',
                  'date_from',
                  'date_to',
                ])
                  if (r[k] is String)
                    ListTile(title: Text(title(k)), subtitle: Text(r[k])),
                for (final k in [
                  'rent_minor',
                  'amount_minor',
                  'paid_minor',
                  if (r['kind'] != 'DEPOSIT') 'refunded_minor',
                  'asking_price_minor',
                  'quote_amount_minor',
                ])
                  if (r[k] is int && r['currency'] is String)
                    ListTile(
                      title: Text(title(k.replaceAll('_minor', ''))),
                      subtitle: Text(minorAmount(r[k], r['currency'])),
                    ),
                if (id is String) ...[
                  if (section == 'Service charges' &&
                      r['record'] == 'SERVICE_CHARGE_BUDGET' &&
                      state == 'APPROVED' &&
                      version is int &&
                      r['categories'] is List &&
                      r['currency'] is String &&
                      actions.containsKey('COMMERCIAL_SERVICE_CHARGE')) ...[
                    _fact(
                      'Period',
                      "${r['period_start']} – ${r['period_end']}",
                    ),
                    for (final cat
                        in (r['categories'] as List).whereType<Json>())
                      if (cat['category'] is String &&
                          cat['expected_minor'] is int)
                        _fact(
                          title(cat['category']),
                          minorAmount(cat['expected_minor'], r['currency']),
                        ),
                    _Proposal(
                      log,
                      'COMMERCIAL_SERVICE_CHARGE',
                      "Request a billed item · ${r['currency']}",
                      (v) => billedItem(r, v),
                      updated,
                      fields: const ['amount', 'description'],
                      picks: {
                        'category': (r['categories'] as List)
                            .whereType<Json>()
                            .map((c) => c['category'])
                            .whereType<String>()
                            .toList(),
                      },
                      currency: r['currency'],
                      period: (
                        DateTime.parse(r['period_start']),
                        DateTime.parse(r['period_end']),
                      ),
                      key: ValueKey("bill.$id.$version"),
                    ),
                  ],
                  if (section == 'Applications') ...[
                    if (owner) ScreeningHistory(r),
                    if (state == 'SUBMITTED' ||
                        (owner && ['RECEIVED', 'APPEAL'].contains(state)))
                      action('APPLICATION_REVIEW', 'Start review', {
                        ...applicantTarget(r, owner),
                      }),
                    if (owner
                        ? criteria.isNotEmpty &&
                              ['UNDER_REVIEW', 'HUMAN_REVIEW'].contains(state)
                        : state == 'SCREENING')
                      action(
                        'APPLICATION_RECOMMEND',
                        'Record a recommendation',
                        applicantTarget(r, owner),
                        fields: [if (!owner) 'criterion'],
                        picks: {
                          if (owner) 'criterion': criteria.keys.toList(),
                          'outcome': owner
                              ? ['MET', 'NOT_MET', 'UNKNOWN', 'WAIVED']
                              : ['MEETS', 'DOES_NOT_MEET'],
                        },
                      ),
                    if (actions.containsKey('APPLICATION_DECIDE'))
                      for (final decision in options)
                        _Proposal(
                          log,
                          'APPLICATION_DECIDE',
                          'Recommend · ${title(decision)}',
                          (v) => applicationDecision(r, owner, decision, v),
                          updated,
                          fields: [
                            if (decision == 'CONDITIONAL') 'condition',
                            if (decision == 'DECLINED') 'explanation',
                          ],
                          picks: {
                            if (decision == 'DECLINED')
                              'reason': applicationReasons,
                          },
                          key: ValueKey('$id.$decision.$state'),
                        ),
                  ],
                  if (section == 'Sales' || section == 'Buyer offers')
                    const Text(
                      'Only the owner can decide a buyer offer or change the sale stage. You can record a recommendation.',
                    ),
                  if (section == 'Buyer offers' &&
                      r['record'] == 'OFFER' &&
                      state == 'SUBMITTED' &&
                      actions.containsKey('SALE_OFFER')) ...[
                    _fact('Funding', title(r['financing'])),
                    _fact('Conditions', r['condition_count'].toString()),
                    _fact(
                      'Expires',
                      DateFormat.yMMMd().add_jm().format(
                        DateTime.parse(r['expires_at']).toLocal(),
                      ),
                    ),
                    if (DateTime.parse(r['expires_at']).isAfter(DateTime.now()))
                      for (final d in const ['ACCEPT', 'DECLINE', 'COUNTER'])
                        _Proposal(
                          log,
                          'SALE_OFFER',
                          d == 'COUNTER'
                              ? 'Recommend a counteroffer'
                              : 'Recommend ${title(d).toLowerCase()}',
                          (v) => offerAdvice(
                            r,
                            d,
                            v['counteroffer'],
                            DateTime.now(),
                          ),
                          updated,
                          fields: d == 'COUNTER'
                              ? const ['counteroffer']
                              : const [],
                          key: ValueKey('$id.$d.$version'),
                        )
                    else
                      const Text('Expired. Review the current offers.'),
                  ],
                  if (section == 'Sales' &&
                      next == 'COMPLETED' &&
                      version is int &&
                      actions.containsKey('SALE_HANDOVER'))
                    _Proposal(
                      log,
                      'SALE_HANDOVER',
                      'Recommend final handover',
                      (_) => {
                        'sale_id': id,
                        'to': 'COMPLETED',
                        'intent': 'RECOMMENDATION',
                        'version': version,
                      },
                      updated,
                    ),
                  if (section == 'Tenancies') ...[
                    if (!owner)
                      action(
                        'AGREEMENT_PREPARE',
                        'Prepare tenancy agreement',
                        {'tenancy_id': id},
                        fields: ['title'],
                        picks: {
                          'agreement_kind': [
                            'RESIDENTIAL_TENANCY',
                            'AMENDMENT',
                          ],
                        },
                      ),
                    if (!owner &&
                        version is int &&
                        ((state == 'ACTIVE' &&
                                actions.containsKey('TENANCY_NOTICE')) ||
                            (state == 'NOTICE_GIVEN' &&
                                actions.containsKey('TENANCY_MOVE_OUT'))))
                      _BusinessDeparture(
                        log,
                        r,
                        updated,
                        (c) => setState(() => last = c),
                        key: ValueKey('end.$id.$version'),
                      ),
                    if (owner &&
                        actions.containsKey('TENANCY_NOTICE') &&
                        version is int)
                      _TenantNotices(
                        log,
                        r,
                        updated,
                        key: ValueKey('$id.$version'),
                      ),
                    if (!owner &&
                        state == 'DRAFT' &&
                        actions.containsKey('AGREEMENT_SIGN') &&
                        r['agreement_id'] is String &&
                        (owner || version is int))
                      _Proposal(
                        log,
                        'AGREEMENT_SIGN',
                        'Send agreement for signature',
                        (_) => {
                          'agreement_id': r['agreement_id'],
                          if (owner)
                            'method': 'ESIGN'
                          else ...{
                            'tenancy_id': id,
                            'version': version,
                          },
                        },
                        updated,
                      ),
                    for (final code in ['TENANCY_RENEW', 'COMMERCIAL_RENEWAL'])
                      if (state == 'ACTIVE' &&
                          actions.containsKey(code) &&
                          r['currency'] is String)
                        _Proposal(
                          log,
                          code,
                          '${title(code)} · ${r["currency"]}',
                          (v) {
                            final rent = inputMinor(v['amount'], r['currency']);
                            return {
                              'tenancy_id': id,
                              if (owner) ...{
                                'rent_minor': rent,
                                'term_months': wholeCount(v['months'], 600),
                                'change_explanation': v['terms'],
                              } else ...{
                                'amount_minor': rent,
                                'currency': r['currency'],
                                'ends_at': v['deadline'],
                                'terms': v['terms'],
                              },
                            };
                          },
                          updated,
                          currency: r['currency'],
                          fields: ['amount', if (owner) 'months', 'terms'],
                          needsDeadline: !owner,
                          key: ValueKey(code),
                        ),
                  ],
                  if (section == 'Repairs' && !owner)
                    const Text(
                      'Open Work orders to compare and recommend vendor quotes.',
                    ),
                  if (section == 'Repairs' && owner) RepairUpdates(r),
                  if ((section == 'Repairs' && owner) ||
                      section == 'Work orders') ...[
                    _QuoteComparison(sdk, log.scope, id, (q) {
                      final terms = repairTerms(q, owner: owner, status: state);
                      return Column(
                        children: [
                          if (!q.expired &&
                              q.status == (owner ? "SUBMITTED" : "RECEIVED"))
                            action(
                              "MAINTENANCE_QUOTE_RECOMMEND",
                              "Recommend quote",
                              {
                                "request_id": id,
                                if (owner) "version": ?version,
                                "quote_id": q.id,
                              },
                              fields: ["note"],
                            ),
                          if (terms != null) ...[
                            if (actions.containsKey("MAINTENANCE_APPROVE") ||
                                actions.containsKey("MAINTENANCE_ASSIGN"))
                              const Text(
                                "Approval or assignment commits the quoted cost through platform payment. Recommend the quote if it exceeds your limit.",
                              ),
                            for (final code in [
                              "MAINTENANCE_APPROVE",
                              "MAINTENANCE_ASSIGN",
                            ])
                              action(
                                code,
                                "${code == "MAINTENANCE_APPROVE" ? "Approve quote from" : "Assign work to"} ${q.provider} · ${minorAmount(q.amount_minor!, q.currency)}",
                                {
                                  ...terms,
                                  "request_id": id,
                                  if (owner) "version": ?version,
                                  if (code == "MAINTENANCE_ASSIGN")
                                    "provider_id": q.provider_ref
                                  else
                                    "decision": "APPROVE",
                                },
                                fields: ["note"],
                              ),
                          ],
                        ],
                      );
                    }),
                    if (state == (owner ? 'TRIAGED' : 'DRAFT'))
                      action('MAINTENANCE_QUOTE_REQUEST', 'Request quotes', {
                        'request_id': id,
                        if (owner) 'version': ?version,
                        if (owner) 'sourcing': 'PLATFORM',
                      }),
                    if (!owner && state == 'QUOTED')
                      const Text(
                        'Organisation staff must approve this work order before assignment.',
                      ),
                    if (owner &&
                        ['ASSIGNED', 'IN_PROGRESS'].contains(state) &&
                        r['currency'] is String)
                      action(
                        'MAINTENANCE_CHANGE_ORDER',
                        "Propose additional cost · ${r['currency']}",
                        {
                          'request_id': id,
                          if (owner) 'version': ?version,
                          'currency': r['currency'],
                        },
                        fields: ['amount', 'reason'],
                        encode: (v) => {
                          'amount_minor': inputMinor(
                            v['amount'],
                            r['currency'],
                          ),
                          'reason': v['reason'],
                        },
                      ),
                    if (owner && state == "COMPLETION_REVIEW") ...[
                      action(
                        'MAINTENANCE_REWORK',
                        'Request rework',
                        {'request_id': id, if (owner) 'version': ?version},
                        fields: ['reason'],
                      ),
                      action(
                        'MAINTENANCE_COMPLETE',
                        'Accept work and request payment',
                        {
                          'request_id': id,
                          if (owner) 'version': ?version,
                          'decision': 'ACCEPT',
                        },
                      ),
                      action(
                        'MAINTENANCE_COMPLETE',
                        'Dispute completion',
                        {
                          'request_id': id,
                          if (owner) 'version': ?version,
                          'decision': 'DISPUTE',
                        },
                        fields: ['note'],
                      ),
                    ],
                  ],
                  if (section == 'Listings') ...[
                    if (owner && version is int)
                      action(
                        'LISTING_EDIT',
                        'Edit listing',
                        {'listing_id': id, 'version': version},
                        fields: ['title', 'description'],
                        encode: (v) => listingCopy(v),
                      ),
                    if (owner &&
                        r['transaction_type'] == 'SHORT_LET' &&
                        r['pricing'] is Json &&
                        r['pricing']['currency'] is String &&
                        actions.containsKey('SHORTLET_RATE'))
                      _Proposal(
                        log,
                        'SHORTLET_RATE',
                        "Propose nightly rate · ${r['pricing']['currency']}",
                        (v) => nightlyPrice(id, r['pricing']['currency'], v),
                        updated,
                        fields: const ['amount', 'minimum_nights'],
                        key: ValueKey('rate.$id'),
                      ),
                    if (state == 'PUBLISHED' || !owner)
                      action(
                        'VIEWING_CREATE',
                        owner
                            ? 'Offer a one-hour visit'
                            : 'Arrange a one-hour visit',
                        {'listing_id': id},
                        schedule: true,
                        fields: [if (!owner) 'prospect_reference'],
                        picks: {
                          if (owner)
                            'capacity': [for (int i = 1; i <= 20; i++) '$i']
                          else
                            'kind': ['IN_PERSON', 'VIRTUAL'],
                        },
                        encode: (v) => viewingWindow(v, owner: owner),
                      ),

                    if (state == 'PUBLISHED')
                      action(
                        'LISTING_PAUSE',
                        'Pause because all viewings are full',
                        {
                          'listing_id': id,
                          'version': ?version,
                          'reason_code': 'VIEWINGS_FULL',
                        },
                      ),
                    if ([
                          'DRAFT',
                          'PAUSED',
                          'READY',
                          'READY_FOR_REVIEW',
                        ].contains(state) &&
                        version is int &&
                        (!owner || listingPriceId(r) != null))
                      action('LISTING_PUBLISH', 'Submit for publication', {
                        'listing_id': id,
                        'version': version,
                        if (owner) 'pricing_version_id': listingPriceId(r),
                      }),
                    action(
                      'LISTING_AVAILABILITY_CONFIRM',
                      'Confirm availability',
                      {'listing_id': id, 'version': ?version},
                    ),
                  ],
                  if (section == 'Viewings') ...[
                    if (state == 'REQUESTED')
                      action('VIEWING_CONFIRM', 'Confirm viewing', {
                        'viewing_id': id,
                        'version': ?version,
                      }),
                    if (['CONFIRMED', 'REQUESTED'].contains(state))
                      action(
                        'VIEWING_CANCEL',
                        'Cancel visit',
                        {'viewing_id': id, 'version': ?version},
                        fields: [if (!owner) 'reason'],
                        picks: {
                          if (owner)
                            'reason_code': [
                              'OWNER_UNAVAILABLE',
                              'PROPERTY_UNAVAILABLE',
                              'SAFETY_CONCERN',
                              'CUSTOMER_REQUEST',
                              'DUPLICATE',
                              'OTHER',
                            ],
                        },
                        encode: (v) => {
                          ...v,
                          if (owner) 'reason': title(v['reason_code']),
                        },
                      ),
                    if (['CONFIRMED', 'REQUESTED'].contains(state))
                      action(
                        'VIEWING_RESCHEDULE',
                        'Reschedule one-hour visit',
                        {'viewing_id': id, 'version': ?version},
                        schedule: true,
                        encode: (v) =>
                            viewingWindow(v, owner: owner, reschedule: true),
                      ),
                    if (state == 'CONFIRMED') ...[
                      if (r['access_code_issued'] != true)
                        action('VIEWING_ATTEND', 'Check in visitor', {
                          'viewing_id': id,
                          'version': ?version,
                        }),
                      if (owner)
                        action(
                          'VIEWING_ATTEND',
                          'Check in with a visitor code',
                          {'viewing_id': id, 'version': ?version},
                          fields: ['access_code'],
                        ),
                    ],
                    if (['CHECKED_IN', 'ATTENDED'].contains(state))
                      action('VIEWING_COMPLETE', 'Record completed visit', {
                        'viewing_id': id,
                        'version': ?version,
                        'outcome': 'COMPLETED',
                      }),
                  ],
                  if (section == 'Night audits') ...[
                    for (final problem in hotelRows(r['exceptions']))
                      _fact(title(problem['code']), problem['quantity']),
                    if (state == 'EXCEPTIONS')
                      const Text(
                        'The organisation must resolve these exceptions before closing the day.',
                      ),
                    if (state == 'READY' &&
                        r['can_request_close'] == true &&
                        r['snapshot_digest'] is String &&
                        r['business_date'] is String &&
                        actions.containsKey('HOTEL_NIGHT_AUDIT_ACTION'))
                      _Proposal(
                        log,
                        'HOTEL_NIGHT_AUDIT_ACTION',
                        "Request approval to close ${r['business_date']}",
                        (_) => {
                          'audit_id': id,
                          'business_date': r['business_date'],
                          'step': 'CLOSE',
                          'snapshot_digest': r['snapshot_digest'],
                        },
                        updated,
                      ),
                  ],
                  if (section == 'Guest requests') ...[
                    if (version is int &&
                        r['reservation_id'] is String &&
                        ['OPEN', 'ACKNOWLEDGED'].contains(state))
                      action(
                        'HOTEL_GUEST_REQUEST',
                        'Update guest request',
                        {
                          'reservation_id': r['reservation_id'],
                          'guest_request_id': id,
                          'version': version,
                        },
                        fields: ['work_note'],
                        picks: {
                          'state': [
                            if (state == 'OPEN') 'ACKNOWLEDGED',
                            'RESOLVED',
                            'CANCELLED',
                          ],
                        },
                        encode: (v) => {
                          'request': v['work_note'],
                          'state': v['state'],
                        },
                      ),
                  ],
                  if (section == 'Tenancies' && owner && version is int) ...[
                    for (final check in tenancyItems(r['checklists']))
                      _fact(
                        "${title(check['phase'])} checklist",
                        title(check['status']),
                      ),
                    if (state == 'PENDING_MOVE_IN')
                      action('TENANCY_MOVE_IN', 'Record move-in', {
                        'tenancy_id': id,
                        'version': version,
                      }),
                    if (r['termination_effective_date'] is String)
                      _fact(
                        'Termination effective',
                        r['termination_effective_date'],
                      ),
                    if (state == 'TERMINATION_PENDING' ||
                        (state == 'ACTIVE' && r['end_date'] != null))
                      action(
                        'TENANCY_MOVE_OUT',
                        'Start move-out',
                        {
                          'tenancy_id': id,
                          'version': version,
                          'action': 'START',
                        },
                        schedule: true,
                        encode: (v) {
                          final day = DateFormat('yyyy-MM-dd').format(
                            DateTime.parse(v['scheduled_for']).toLocal(),
                          );
                          final floor =
                              r['termination_effective_date'] ?? r['end_date'];
                          if (floor is String && day.compareTo(floor) < 0) {
                            throw const GatewayError(
                              422,
                              'DATE_BEFORE_TERM_END',
                            );
                          }
                          return {'move_out_date': day};
                        },
                      ),
                    if (r['move_out'] case final Json departure) ...[
                      _fact('Move-out', title(departure['status'])),
                      _fact('Agreed date', departure['move_out_date']),
                      _fact(
                        'Key return',
                        departure['keys_returned'] == true
                            ? 'Confirmed'
                            : 'Waiting for confirmation',
                      ),
                      if (departure['return_to_market']
                          case final bool available)
                        _fact(
                          'Owner decision',
                          available ? 'Return to market' : 'Keep off market',
                        ),
                      for (final step in departureSteps(r))
                        if (step == 'COMPLETE' &&
                            actions.containsKey('TENANCY_MOVE_OUT'))
                          _Proposal(
                            log,
                            'TENANCY_MOVE_OUT',
                            'Complete move-out',
                            (v) => {
                              ...departureTarget(r, step),
                              'return_to_market':
                                  v['availability'] == 'RETURN_TO_MARKET',
                            },
                            updated,
                            picks: const {
                              'availability': [
                                'KEEP_OFF_MARKET',
                                'RETURN_TO_MARKET',
                              ],
                            },
                            key: ValueKey('finish.$id.$version'),
                          )
                        else
                          action(
                            'TENANCY_MOVE_OUT',
                            title(step),
                            departureTarget(r, step),
                            schedule: step == 'SCHEDULE_INSPECTION',
                            encode: (v) => {
                              if (step == 'SCHEDULE_INSPECTION')
                                'inspection_at': v['scheduled_for'],
                            },
                          ),
                      if (departureSteps(r).contains('SCHEDULE_INSPECTION') &&
                          !departureSteps(r).contains('COMPLETE_INSPECTION'))
                        const Text(
                          'The owner must submit the move-out checklist before inspection can be completed.',
                        ),
                    ],
                  ],
                  if (section == 'Visits') ...[
                    _fact('Type of work', title(r['purpose'] ?? '')),
                    _fact('Due by', r['due_by']),
                    if (r['quote_valid_until'] is String)
                      _fact('Quote expiry', when(r['quote_valid_until'])),
                    if (state == 'REQUESTED')
                      const Text('Waiting for the professional to quote.'),
                    if (state == 'QUOTING')
                      const Text(
                        'The owner must review the quote and appoint the professional.',
                      ),
                    if (r['report_submitted_at'] is String)
                      _fact('Report submitted', when(r['report_submitted_at'])),
                    if (state == 'REPORT_SUBMITTED')
                      const Text('The owner must review the report.'),
                    if (state == 'ACCEPTED')
                      const Text('The owner accepted the report.'),
                  ],
                  if (section == 'Visits' &&
                      version is int &&
                      r['room_open'] == true &&
                      ['APPOINTED', 'IN_PROGRESS'].contains(state))
                    action(
                      'PROFESSIONAL_DATA_ROOM_GRANT',
                      r['access_granted'] == true
                          ? 'Replace document access'
                          : 'Grant document access',
                      {'appointment_id': id, 'version': version},
                      picks: {
                        'category': [
                          'TITLE',
                          'SURVEY',
                          'PLANNING',
                          'VALUATION',
                          'INSPECTION',
                          'TAX',
                          'LEGAL',
                          'FINANCIAL',
                          'OTHER',
                        ],
                        'days': [for (int n = 1; n <= 30; n++) '$n'],
                      },
                      encode: (v) => {
                        'categories': [v['category']],
                        'expires_in_days': wholeCount(v['days'], 30),
                      },
                    ),
                  if (section == 'Visits' && r['grant_expires_at'] is String)
                    _fact('Access expires', when(r['grant_expires_at'])),
                  if (section == 'Visits' && r['shared_categories'] is List)
                    _fact(
                      'Shared categories',
                      (r['shared_categories'] as List)
                          .map((c) => title(c))
                          .join(', '),
                    ),
                  if (section == 'Visits' &&
                      version is int &&
                      r['access_granted'] == true)
                    action(
                      'PROFESSIONAL_DATA_ROOM_REVOKE',
                      'Revoke document access',
                      {'appointment_id': id, 'version': version},
                    ),
                  if (section == 'Room status' &&
                      !owner &&
                      version is int &&
                      r['record'] == 'PHYSICAL_ROOM') ...[
                    _fact('Room code', r['room_code']),
                    if (roomTransitions(state).isNotEmpty) ...[
                      const Text(
                        "Confirm identity before marking a room ready. Blocking a room can stop sales.",
                      ),
                      action(
                        'HOTEL_ROOM_STATUS',
                        'Change room status',
                        {'room_id': id, 'expected_version': version},
                        fields: ['reason'],
                        picks: {'status': roomTransitions(state)},
                      ),
                    ] else
                      const Text('Organisation staff must release this room.'),
                  ],
                  if (section == 'Reservations' &&
                      !owner &&
                      version is int &&
                      ['CONFIRMED', 'CHECKED_IN'].contains(state) &&
                      actions.containsKey('HOTEL_ROOM_ASSIGN'))
                    ExpansionTile(
                      title: const Text("Find a room"),
                      children: [
                        Load(
                          () => sdk.p246(
                            query: P246Query({
                              ...log.scope,
                              'reservation_id': id,
                              'room_view': 'OPTIONS',
                            }),
                          ),
                          (d) {
                            if (d.mandate_id != widget.x.mandate_id ||
                                d.mandate_source != 'BUSINESS' ||
                                d.property_id != widget.x.property_id) {
                              return const Text("Check the reservation.");
                            }
                            return records(
                              d.items
                                  .where(
                                    (y) =>
                                        roomAssignment(y.data, id, version) !=
                                        null,
                                  )
                                  .map(
                                    (y) => Column(
                                      children: [
                                        Text(
                                          "${y.room_code} · ${y.date_from} – ${y.date_to}",
                                        ),
                                        action(
                                          'HOTEL_ROOM_ASSIGN',
                                          "Assign ${y.name} · slot ${y.slot}",
                                          roomAssignment(y.data, id, version)!,
                                          fields: ['reason'],
                                        ),
                                      ],
                                    ),
                                  ),
                            );
                          },
                        ),
                      ],
                    ),
                  if (section == 'Reservations' && owner) ...[
                    if (r['guests'] is int) Text("Guests: ${r['guests']}"),
                    if (version is int && version > 0) ...[
                      if (state == 'PENDING_APPROVAL')
                        for (final decision in ['APPROVE', 'DECLINE'])
                          action(
                            'SHORTLET_BOOKING_CHANGE',
                            '${title(decision)} reservation',
                            {
                              'booking_id': id,
                              'version': version,
                              'action': decision,
                            },
                          ),
                      if ([
                        'HOLD',
                        'CONFIRMED',
                        'PENDING_PAYMENT',
                      ].contains(state))
                        action(
                          'SHORTLET_BOOKING_CHANGE',
                          'Cancel reservation (may trigger a refund)',
                          {
                            'booking_id': id,
                            'version': version,
                            'action': 'CANCEL',
                          },
                          picks: {
                            'reason_code': [
                              'PROPERTY_UNAVAILABLE',
                              'GUEST_REQUEST',
                              'SAFETY_CONCERN',
                            ],
                          },
                        ),
                      if (state == 'CONFIRMED') ...[
                        action('SHORTLET_CHECK_IN', 'Check guest in', {
                          'booking_id': id,
                          'version': version,
                        }),
                        action(
                          'SHORTLET_BOOKING_CHANGE',
                          'Report a no-show after arrival day',
                          {
                            'booking_id': id,
                            'version': version,
                            'action': 'NO_SHOW',
                          },
                        ),
                      ],
                      if (state == 'CHECKED_IN')
                        action(
                          'SHORTLET_CHECK_OUT',
                          'Check guest out and schedule cleaning',
                          {'booking_id': id, 'version': version},
                        ),
                    ],
                    if (actions.containsKey('SHORTLET_TURNOVER') &&
                        [
                          'CONFIRMED',
                          'CHECKED_IN',
                          'CHECKED_OUT',
                          'COMPLETED',
                        ].contains(state))
                      _CommandForm(
                        'Schedule turnover',
                        ['checklist'],
                        const {
                          'job_type': [
                            'CLEANING',
                            'INSPECTION',
                            'RESTOCK',
                            'MAINTENANCE_CHECK',
                          ],
                        },
                        (values, key) async {
                          final items = (values['checklist'] as String)
                              .split('\n')
                              .map((v) => v.trim())
                              .where((v) => v.isNotEmpty)
                              .toList();
                          if (items.length > 50) {
                            throw const GatewayError(422, 'CHECKLIST_TOO_LONG');
                          }
                          last = await log.perform('SHORTLET_TURNOVER', {
                            'booking_id': id,
                            'version': version,
                            'job_type': values['job_type'],
                            'assignee_type': 'MANAGER',
                            'assignee_ref_id': widget.x.source_assignment_id,
                            'checklist': items,
                            'scheduled_for': values['scheduled_for'],
                          }, key);
                        },
                        updated,
                        scheduled: true,
                        key: ValueKey('turnover.$id.$refresh'),
                      ),
                  ],
                  if (section == 'Reservations' && !owner) ...[
                    for (final stay in hotelRows(r['active_stays']))
                      action(
                        'HOTEL_GUEST_REQUEST',
                        "Guest request · ${stay['room']}",
                        {'reservation_id': id, 'stay_id': stay['stay_id']},
                        fields: ['request'],
                        picks: {
                          'kind': [
                            'HOUSEKEEPING',
                            'MAINTENANCE',
                            'SERVICE',
                            'ACCESSIBILITY',
                            'OTHER',
                          ],
                        },
                      ),
                    for (final folio in hotelRows(r['open_folios'])) ...[
                      action(
                        'HOTEL_FOLIO_RECOMMEND',
                        "Recommend a folio correction · ${folioRoom(r, folio)}",
                        {'folio_id': folio['id']},
                        fields: ['recommendation'],
                      ),
                      if (actions.containsKey('HOTEL_FOLIO_RECOMMEND'))
                        const Text(
                          'The front desk decides whether to change the balance.',
                        ),
                    ],
                  ],
                  if (section == 'Sales' &&
                      version is int &&
                      next != null &&
                      next != 'COMPLETED')
                    action(
                      'SALE_CONDITION',
                      'Recommend ${title(next).toLowerCase()}',
                      {
                        'sale_id': id,
                        'version': version,
                        'to': next,
                        'intent': 'RECOMMENDATION',
                      },
                    ),
                ],
              ],
            );
          }

          return Column(
            children: [
              if (actions.isEmpty && (registry.record_views?.isEmpty ?? true))
                const Text('No actions available. Refresh your authority.'),
              if (actions.isNotEmpty) _ConfirmIdentity(sdk),
              if (actions.isNotEmpty)
                _Approvals(
                  log,
                  actions,
                  (c) {
                    last = c;
                    updated();
                  },
                  updated,
                  key: ValueKey('approvals.$refresh'),
                ),
              if (owner &&
                  actions['LISTING_CREATE'] != null &&
                  actions['LISTING_CREATE']!.approval != 'ALWAYS')
                OwnerListingDraft(
                  (values, key) async {
                    last = await log.perform('LISTING_CREATE', {
                      'property_id': widget.x.property_id,
                      ...values,
                    }, key);
                  },
                  updated,
                  key: ValueKey('draft.${widget.x.mandate_id}.$refresh'),
                ),
              if (owner && actions.containsKey('PROFESSIONAL_REQUEST'))
                ExpansionTile(
                  title: const Text("Find a professional for a visit"),
                  children: [
                    DropdownButtonFormField<String>(
                      initialValue: occupation,
                      decoration: const InputDecoration(
                        labelText: 'Profession',
                      ),
                      items: [
                        const DropdownMenuItem(
                          value: '',
                          child: Text('All professions'),
                        ),
                        for (final value in [
                          'VALUER',
                          'SURVEYOR',
                          'LAWYER',
                          'INSPECTOR',
                          'ARCHITECT',
                          'ENGINEER',
                          'AUDITOR',
                          'QUANTITY_SURVEYOR',
                          'PRINCIPAL_CONTRACTOR',
                        ])
                          DropdownMenuItem(
                            value: value,
                            child: Text(title(value)),
                          ),
                      ],
                      isExpanded: true,
                      onChanged: (v) => occupation = v ?? '',
                    ),
                    TextField(
                      decoration: const InputDecoration(
                        labelText: 'Region',
                        hintText: 'NG-LA',
                      ),
                      onChanged: (v) => region = v.trim().toUpperCase(),
                    ),
                    TextField(
                      decoration: const InputDecoration(
                        labelText: 'Language code',
                        hintText: 'en',
                      ),
                      maxLength: 2,
                      onChanged: (v) => language = v.trim().toLowerCase(),
                    ),
                    OutlinedButton(
                      onPressed: () => setState(
                        () => filters = {
                          if (occupation.isNotEmpty) 'profession': occupation,
                          if (region.isNotEmpty) 'region': region,
                          if (language.isNotEmpty) 'language': language,
                        },
                      ),
                      child: const Text('Search directory'),
                    ),
                    const Text(
                      'Up to 20 verified professionals. Narrow your search by region or language.',
                    ),
                    Load(
                      () => sdk.p227(
                        query: P227Query({...log.scope, ...filters}),
                      ),
                      (result) => result.mandate_id != widget.x.mandate_id
                          ? const Text('Check this mandate.')
                          : records(
                              result.items
                                  .where((item) => item.verified)
                                  .map(
                                    (item) => Column(
                                      key: ValueKey(item.account_id),
                                      children: [
                                        ListTile(
                                          title: Text(item.display_name),
                                          subtitle: Text(
                                            '${title(item.profession)} · Verified · ${item.completed_appointments} completed appointments',
                                          ),
                                        ),
                                        Text(
                                          [
                                            ...item.regions,
                                            ...?item.languages,
                                          ].join(', '),
                                        ),
                                        if (item.fee_currency != null &&
                                            item.fee_from_minor != null)
                                          Text(
                                            'From ${minorAmount(item.fee_from_minor!, item.fee_currency!)}. Confirm the full quote with the owner.',
                                          ),
                                        action(
                                          'PROFESSIONAL_REQUEST',
                                          'Request a visit · ${item.display_name}',
                                          {
                                            'professional_ref': item.account_id,
                                            'professional_label':
                                                item.display_name,
                                            if (item.fee_currency != null)
                                              'currency': item.fee_currency,
                                          },
                                          fields: ['scope'],
                                          picks: {
                                            'purpose': [
                                              'VALUATION',
                                              'SURVEY',
                                              'LEGAL_DUE_DILIGENCE',
                                              'TITLE_SEARCH',
                                              'INSPECTION',
                                              'TAX_ADVICE',
                                              'CONVEYANCING',
                                              'OTHER',
                                            ],
                                          },
                                        ),
                                      ],
                                    ),
                                  ),
                            ),
                      key: ValueKey(filters),
                    ),
                  ],
                ),
              if (actions.containsKey('COMMERCIAL_FIT_OUT'))
                _Proposal(
                  log,
                  'COMMERCIAL_FIT_OUT',
                  'Request a fit-out',
                  (v) => {'scope': v['scope']},
                  updated,
                  fields: const ['scope'],
                ),
              if (has('MAINTENANCE') || has('SUPPLY'))
                _Suppliers(
                  log,
                  actions,
                  updated,
                  key: ValueKey('supplier.$refresh'),
                ),
              if (actions.keys.any((k) => k != 'OWNER_APPROVAL_REQUEST'))
                action(
                  'OWNER_APPROVAL_REQUEST',
                  'Ask the principal a question',
                  {},
                  fields: ['summary'],
                  picks: {
                    'requested_action': actions.keys
                        .where((v) => v != 'OWNER_APPROVAL_REQUEST')
                        .toList(),
                  },
                ),
              if (!owner)
                action(
                  'HOTEL_NIGHT_AUDIT_ACTION',
                  'Validate a trading day',
                  {'step': 'VALIDATE'},
                  schedule: true,
                  encode: (v) => {
                    'business_date': DateFormat(
                      'yyyy-MM-dd',
                    ).format(DateTime.parse(v['scheduled_for']).toLocal()),
                  },
                ),
              action(
                'MAINTENANCE_CREATE',
                'Request maintenance',
                {},
                fields: ['title', owner ? 'description' : 'reason'],
                picks: {
                  if (owner)
                    'category': [
                      'PLUMBING',
                      'ELECTRICAL',
                      'MASONRY',
                      'CARPENTRY',
                      'PAINTING',
                    ],
                  if (owner)
                    'priority': ['NORMAL', 'LOW', 'HIGH', 'EMERGENCY']
                  else
                    'kind': [
                      'CORRECTIVE',
                      'INSPECTION_FINDING',
                      'SAFETY',
                      'GUEST_REQUEST',
                      'QUALITY_ISSUE',
                    ],
                },
              ),
              action(
                'LAND_INSPECT',
                'Record a land inspection',
                {},
                fields: ['observations'],
              ),
              action(
                'COMMERCIAL_INSPECT',
                'Record a commercial inspection',
                {},
                fields: ['observations'],
              ),
              action(
                'LAND_ISSUE_REPORT',
                'Report encroachment',
                {'issue_type': 'ENCROACHMENT'},
                fields: ['description'],
              ),
              Wrap(
                spacing: 6,
                children: [
                  for (final s in sections.entries)
                    if (visible(s.key, s.value))
                      ChoiceChip(
                        label: Text(s.key),
                        selected: section == s.key,
                        onSelected: (enabled) => setState(() {
                          positions.clear();
                          section = enabled ? s.key : '';
                        }),
                      ),
                ],
              ),
              if (owner)
                for (final c in const [
                  ('ACCESS_ISSUE', 'REQUEST', 'Temporary access'),
                  ('ACCESS_REVOKE', 'REVOKE', 'Review access'),
                  ('INSURANCE_INCIDENT', 'POLICY', 'Insurance claims'),
                ])
                  if (actions.containsKey(c.$1))
                    ExpansionTile(
                      title: Text(c.$3),
                      key: ValueKey('${c.$1}.$refresh'),
                      children: [
                        Load(
                          () => sdk.p290(
                            query: P290Query({...log.scope, 'control': c.$2}),
                          ),
                          (d) {
                            if (d.mandate_id != widget.x.mandate_id ||
                                d.property_id != widget.x.property_id ||
                                d.mandate_source != 'OWNER' ||
                                d.control != c.$2) {
                              return const Text(
                                'Refresh the property to confirm the assignment.',
                              );
                            }
                            return _Controls(widget.g, d, (values, key) async {
                              last = await log.perform(c.$1, values, key);
                            }, updated);
                          },
                        ),
                      ],
                    ),
              if (sections.containsKey(section) &&
                  visible(section, sections[section]!))
                Load(
                  () => read(section),
                  (d) {
                    final page = d['page'] as Json?;
                    final next = page?['has_more'] == true
                        ? (page?['next_cursor'] as String?)
                        : null;
                    return Column(
                      children: [
                        if (positions.isNotEmpty || next != null)
                          Wrap(
                            crossAxisAlignment: WrapCrossAlignment.center,
                            children: [
                              TextButton(
                                onPressed: positions.isEmpty
                                    ? null
                                    : () => setState(() {
                                        positions.removeLast();
                                      }),
                                child: const Text('Previous page'),
                              ),
                              Semantics(
                                liveRegion: true,
                                child: Text('Page ${positions.length + 1}'),
                              ),
                              TextButton(
                                onPressed: next == null
                                    ? null
                                    : () => setState(() => positions.add(next)),
                                child: const Text('Next page'),
                              ),
                            ],
                          ),
                        records((d['items'] as List).cast<Json>().map(row)),
                      ],
                    );
                  },
                  key: ValueKey('$section.$refresh.${positions.length}'),
                ),
              ExpansionTile(
                title: const Text('Request history'),
                children: [
                  Load(
                    () => sdk.p058(query: P058Query(log.scope)),
                    (r) => records(
                      r.items
                          .where(
                            (v) => log.matches(v.data, v.action, v.command_key),
                          )
                          .map((v) => receipt(P059Result(v.data))),
                    ),
                    key: ValueKey(refresh),
                  ),
                ],
              ),
            ],
          );
        },
        key: ValueKey('registry.$refresh'),
      ),
    ],
  );
}

class _CommandForm extends StatefulWidget {
  const _CommandForm(
    this.name,
    this.fields,
    this.choices,
    this.apply,
    this.done, {
    this.scheduled = false,
    super.key,
  });
  final bool scheduled;
  final String name;
  final List<String> fields;
  final Map<String, List<String>> choices;
  final Future<void> Function(Json, String) apply;
  final VoidCallback done;
  @override
  State<_CommandForm> createState() => _CommandFormState();
}

class _CommandFormState extends State<_CommandForm> {
  DateTime? scheduled;
  final values = <String, String>{};
  @override
  Widget build(BuildContext context) => ExpansionTile(
    title: Text(widget.name),
    children: [
      if (widget.scheduled)
        _LocalTime(
          'Scheduled time',
          scheduled,
          (v) => setState(() => scheduled = v),
        ),
      for (final k in widget.fields)
        TextField(
          decoration: InputDecoration(
            labelText: title(k),
            helperText: k == 'prospect_reference'
                ? 'Use the lead reference. Omit personal details.'
                : null,
            helperMaxLines: 2,
          ),
          keyboardType: k == 'access_code' ? TextInputType.number : null,
          obscureText: k == 'access_code',
          enableSuggestions: k != 'access_code',
          autocorrect: k != 'access_code',
          maxLength: k == 'access_code'
              ? 6
              : k == 'summary'
              ? 500
              : k == 'title'
              ? 160
              : 1000,
          maxLines: k == 'title' || k == 'access_code' ? 1 : 3,
          onChanged: (v) => values[k] = v.trim(),
        ),
      for (final e in widget.choices.entries)
        DropdownButtonFormField<String>(
          isExpanded: true,
          decoration: InputDecoration(labelText: title(e.key)),
          items: [
            for (final v in e.value)
              DropdownMenuItem(value: v, child: Text(title(v))),
          ],
          onChanged: (v) => values[e.key] = v ?? '',
        ),
      NativeDecision(widget.name, (key) async {
        if (widget.fields.any(
              (k) =>
                  (values[k]?.length ?? 0) <
                  (['maximum_units', 'total_months', 'amount'].contains(k)
                      ? 1
                      : ['region_code', 'country_code'].contains(k)
                      ? 2
                      : 3),
            ) ||
            widget.choices.entries.any(
              (e) => !e.value.contains(values[e.key]),
            )) {
          throw const GatewayError(422, 'MISSING_FIELDS');
        }
        if (widget.fields.contains('access_code') &&
            !RegExp(r'^[0-9]{6}$').hasMatch(values['access_code'] ?? '')) {
          throw const GatewayError(422, 'MISSING_FIELDS');
        }
        if (widget.scheduled && scheduled == null) {
          throw const GatewayError(422, 'MISSING_FIELDS');
        }
        await widget.apply({
          ...values,
          if (widget.scheduled)
            'scheduled_for': scheduled!.toUtc().toIso8601String(),
        }, key);
      }, widget.done),
    ],
  );
}

Json? repairTerms(
  P128ResultQuotesItem q, {
  required bool owner,
  required String? status,
}) {
  if (!owner ||
      status != "APPROVAL_PENDING" ||
      q.expired ||
      q.status != "SUBMITTED" ||
      q.source != "ARTISAN_SERVICE" ||
      q.provider_ref == null ||
      q.amount_minor == null ||
      q.amount_minor! < 0 ||
      !RegExp(r"^[A-Z]{3}$").hasMatch(q.currency)) {
    return null;
  }
  return {
    "quote_id": q.id,
    "amount_minor": q.amount_minor,
    "currency": q.currency,
    "payment_collection": "PLATFORM",
  };
}

Json listingCopy(Json values) {
  final name = values['title'] as String;
  if (name.trim().length < 5 || name.length > 160) {
    throw const GatewayError(422, 'INVALID_TITLE');
  }
  return {
    'title': name.trim(),
    'description': values['description'],
    if (values.containsKey('transaction_type')) ...{
      'transaction_type': values['transaction_type'],
      'details': ownerDraftDetails(values),
    },
  };
}

Json nightlyPrice(String id, String currency, Json values) {
  final start = DateTime.tryParse(values['start_date'] ?? '');
  final end = DateTime.tryParse(values['end_date'] ?? '');
  final amount = inputMinor(values['amount'], currency);
  if (start == null || end == null || end.isBefore(start) || amount <= 0) {
    throw const GatewayError(422, 'INVALID_NIGHTS');
  }
  return {
    'listing_id': id,
    'currency': currency,
    'amount_minor': amount,
    'start_date': values['start_date'],
    'end_date': values['end_date'],
    'min_nights': wholeCount(values['minimum_nights'], 365),
  };
}

List<String> roomTransitions(String? state) => switch (state) {
  'UNSET' => ['VACANT_DIRTY', 'BLOCKED', 'OUT_OF_ORDER'],
  'VACANT_DIRTY' => ['VACANT_CLEAN', 'BLOCKED', 'OUT_OF_ORDER'],
  'VACANT_CLEAN' => ['INSPECTED', 'VACANT_DIRTY', 'BLOCKED', 'OUT_OF_ORDER'],
  'INSPECTED' => ['VACANT_CLEAN', 'VACANT_DIRTY', 'BLOCKED', 'OUT_OF_ORDER'],
  'OCCUPIED' => ['BLOCKED', 'OUT_OF_ORDER'],
  _ => [],
};

Json? roomAssignment(Json room, String reservation, int version) {
  if (room['record'] != 'ASSIGNMENT_OPTION' ||
      room['reservation_id'] != reservation ||
      room['reservation_version'] != version ||
      room['room_id'] is! String ||
      room['reservation_room_id'] is! String ||
      room['slot'] is! int ||
      room['room_status_version'] is! int ||
      !['INSPECTED', 'VACANT_CLEAN'].contains(room['state'])) {
    return null;
  }
  return {
    for (final k in [
      'reservation_id',
      'reservation_version',
      'reservation_room_id',
      'room_id',
      'room_status_version',
      'slot',
    ])
      k: room[k],
  };
}

/// Check the original command without creating a replacement command key.
class ReceiptHistory extends StatefulWidget {
  const ReceiptHistory(
    this.sdk,
    this.actor,
    this.firm,
    this.pending, {
    super.key,
  });
  final ManagerClient sdk;
  final String actor;
  final String? firm;
  final bool pending;
  @override
  State<ReceiptHistory> createState() => _ReceiptHistoryState();
}

class _ReceiptHistoryState extends State<ReceiptHistory> {
  int page = 0;
  late String choice = widget.pending ? 'UNCERTAIN' : '';
  final checks = <String, P060Result>{};
  String? reading, problem;
  Future<void> check(P058ResultItemsItem item) async {
    if (reading != null) return;
    setState(() {
      reading = item.id;
      problem = null;
    });
    try {
      final result = await widget.sdk.p060(
        path: P060Path({'command_id': item.id}),
      );
      if (!mounted) return;
      if (result.id != item.id ||
          result.actor_account_id != widget.actor ||
          result.firm_id != widget.firm ||
          result.mandate_source != item.mandate_source ||
          result.mandate_id != item.mandate_id ||
          result.property_id != item.property_id ||
          result.command_key != item.command_key ||
          result.action != item.action) {
        throw const GatewayError(403, 'WRONG_RECEIPT');
      }
      checks[item.id] = result;
    } catch (e) {
      if (mounted) problem = describe(e);
    } finally {
      if (mounted) setState(() => reading = null);
    }
  }

  @override
  Widget build(BuildContext context) => Column(
    crossAxisAlignment: CrossAxisAlignment.stretch,
    children: [
      DropdownButtonFormField<String>(
        initialValue: choice,
        isExpanded: true,
        decoration: const InputDecoration(labelText: 'Action status'),
        items:
            const {
                  '': 'All outcomes',
                  'UNCERTAIN': 'Awaiting confirmation',
                  'COMMITTED': 'Confirmed',
                  'DENIED': 'Denied',
                  'CONFLICT': 'Conflicts',
                }.entries
                .map(
                  (e) => DropdownMenuItem(value: e.key, child: Text(e.value)),
                )
                .toList(),
        onChanged: reading != null
            ? null
            : (v) => setState(() {
                page = 0;
                choice = v ?? '';
                problem = null;
              }),
      ),
      if (problem != null) Semantics(liveRegion: true, child: Text(problem!)),
      Load(
        () => widget.sdk.p058(
          query: P058Query({
            if (widget.firm == null)
              'workspace': 'PERSONAL'
            else
              'firm_id': widget.firm,
            'limit': 25,
            'offset': 25 * page,
            'view': 'SUMMARY',
            if (choice != '') 'outcome': choice,
          }),
        ),
        (p) => Column(
          children: [
            records(
              p.items
                  .where(
                    (item) =>
                        item.actor_account_id == widget.actor &&
                        item.firm_id == widget.firm &&
                        (choice.isEmpty ||
                            (choice == 'UNCERTAIN'
                                ? !commandFinal(item.state)
                                : choice == item.state)),
                  )
                  .map((item) {
                    final latest = checks[item.id];
                    final state = latest?.state ?? item.state;
                    return ExpansionTile(
                      key: ValueKey(item.id),
                      title: Text(title(item.action)),
                      subtitle: Text(
                        commandFinal(state)
                            ? title(state)
                            : 'Awaiting confirmation',
                      ),
                      children: [
                        _fact('Action reference', item.id),
                        _fact('Requested', when(item.created_at)),
                        if (!commandFinal(state)) const Text(commandPending),
                        if (latest?.details_withheld == true)
                          const Text(
                            'Only the outcome is available. You need current property access to see further details.',
                          ),
                        if (latest?.message != null) Text(latest!.message!),
                        if (reading == item.id) const LinearProgressIndicator(),
                        OutlinedButton(
                          onPressed: reading == null ? () => check(item) : null,
                          child: const Text('Check original request'),
                        ),
                      ],
                    );
                  }),
            ),
            if (page > 0 || p.has_more)
              Wrap(
                crossAxisAlignment: WrapCrossAlignment.center,
                children: [
                  TextButton(
                    onPressed: page > 0 && reading == null
                        ? () => setState(() => page--)
                        : null,
                    child: const Text('Newer actions'),
                  ),
                  Text('Page ${page + 1}'),
                  TextButton(
                    onPressed: p.has_more && reading == null
                        ? () => setState(() => page++)
                        : null,
                    child: const Text('Older actions'),
                  ),
                ],
              ),
          ],
        ),
        key: ValueKey('$choice.$page'),
      ),
    ],
  );
}

const _leaseKinds = {'RENT_LONG_TERM', 'COMMERCIAL_LEASE', 'LAND_LEASE'};
const _furnishing = ['UNFURNISHED', 'SEMI_FURNISHED', 'FURNISHED'];
Json ownerDraftDetails(Json fields) {
  const invalid = GatewayError(422, 'INVALID_LISTING_TERMS');
  String requiredText(String k, int length) {
    final text = (fields[k] as String? ?? '').trim();
    if (text.isEmpty || text.length > length) {
      throw invalid;
    }
    return text;
  }

  int units(String name, int max) {
    final value = int.tryParse(requiredText(name, 4));
    if (value == null || value < 1 || value > max) {
      throw invalid;
    }
    return value;
  }

  String clock(String k) {
    final raw = requiredText(k, 5);
    if (!RegExp(r'^([01][0-9]|2[0-3]):[0-5][0-9]$').hasMatch(raw)) {
      throw invalid;
    }
    return raw;
  }

  final offer = fields['transaction_type'];
  final highlights = (fields['highlights'] as String? ?? '')
      .split('\n')
      .map((v) => v.trim())
      .where((v) => v.isNotEmpty)
      .toList();
  if (highlights.length > 10) {
    throw invalid;
  }
  final details = <String, dynamic>{
    if (highlights.isNotEmpty) 'highlights': highlights,
  };
  if (_leaseKinds.contains(offer)) {
    details['min_term_months'] = units('min_term_months', 600);
    if (offer == 'RENT_LONG_TERM') {
      if (!_furnishing.contains(fields['furnishing'])) {
        throw invalid;
      }
      details['furnishing'] = fields['furnishing'];
    } else {
      details['permitted_use'] = requiredText('permitted_use', 200);
    }
  } else if (offer == 'SALE') {
    final code = requiredText(
      'title_document_type',
      40,
    ).toUpperCase().replaceAll(RegExp(r'\s+'), '_');
    if (!RegExp(r'^[A-Z][A-Z0-9_]{1,39}$').hasMatch(code)) {
      throw invalid;
    }
    details['title_document_type'] = code;
  } else if (offer == 'SHORT_LET') {
    details.addAll({
      'max_guests': units('max_guests', 100),
      'min_nights': units('min_nights', 365),
      'check_in_time': clock('check_in_time'),
      'check_out_time': clock('check_out_time'),
    });
  } else {
    throw invalid;
  }
  return details;
}

class OwnerListingDraft extends StatefulWidget {
  const OwnerListingDraft(this.submit, this.done, {super.key});
  final Future<void> Function(Json, String) submit;
  final VoidCallback done;
  @override
  State<OwnerListingDraft> createState() => _OwnerListingDraftState();
}

class _OwnerListingDraftState extends State<OwnerListingDraft> {
  final form = GlobalKey<FormState>();
  final data = <String, dynamic>{};
  String? offer;
  Widget area(
    String field,
    String label,
    int max, {
    int? bound,
    int min = 1,
    int lines = 1,
  }) => TextFormField(
    key: ValueKey(field),
    decoration: InputDecoration(labelText: label),
    maxLength: max,
    maxLines: lines,
    keyboardType: bound == null ? null : TextInputType.number,
    onSaved: (v) => data[field] = v?.trim(),
    validator: (value) {
      final v = value?.trim() ?? '';
      if (v.length < min) {
        return 'Enter at least $min characters.';
      }
      if (field == 'highlights' &&
          v.split('\n').where((x) => x.trim().isNotEmpty).length > 10) {
        return 'Use up to ten lines.';
      }
      if (bound != null) {
        final n = int.tryParse(v);
        if (n == null || n < 1 || n > bound) {
          return 'Choose a value from 1 to $bound.';
        }
      }
      return null;
    },
  );
  Widget time(String field, String name) => ListTile(
    title: Text(name),
    subtitle: Text(data[field] ?? 'Choose a local time'),
    trailing: const Icon(Icons.access_time),
    onTap: () async {
      final t = await showTimePicker(
        context: context,
        initialTime: TimeOfDay(
          hour: field == 'check_in_time' ? 15 : 11,
          minute: 0,
        ),
      );
      if (t != null && mounted) {
        setState(
          () => data[field] =
              "${t.hour.toString().padLeft(2, '0')}:${t.minute.toString().padLeft(2, '0')}",
        );
      }
    },
  );
  @override
  Widget build(BuildContext context) => ExpansionTile(
    title: const Text("Draft a listing"),
    maintainState: true,
    children: [
      Form(
        key: form,
        child: Column(
          children: [
            area('title', 'Listing title', 160, min: 5),
            area('description', 'Property description', 2000, min: 5, lines: 4),
            DropdownButtonFormField<String>(
              decoration: const InputDecoration(labelText: 'Offer'),
              isExpanded: true,
              items: [
                for (final k in [..._leaseKinds, 'SALE', 'SHORT_LET'])
                  DropdownMenuItem(value: k, child: Text(title(k))),
              ],
              validator: (v) => v == null ? 'Choose an offer.' : null,
              onChanged: (v) => setState(() {
                offer = v;
                data.clear();
                data['transaction_type'] = v;
              }),
            ),
            if (offer == 'RENT_LONG_TERM')
              DropdownButtonFormField<String>(
                decoration: const InputDecoration(labelText: 'Furnishing'),
                isExpanded: true,
                items: [
                  for (final k in _furnishing)
                    DropdownMenuItem(value: k, child: Text(title(k))),
                ],
                onChanged: (v) => data['furnishing'] = v,
                validator: (v) => v == null ? 'Choose the furnishing.' : null,
              ),
            if (_leaseKinds.contains(offer))
              area('min_term_months', 'Minimum term in months', 3, bound: 600),
            if (offer == 'LAND_LEASE' || offer == 'COMMERCIAL_LEASE')
              area('permitted_use', 'Permitted use', 200),
            if (offer == 'SALE')
              area('title_document_type', 'Title document', 40, min: 2),
            if (offer == 'SHORT_LET') ...[
              area('max_guests', 'Maximum guests', 3, bound: 100),
              area('min_nights', 'Minimum nights', 3, bound: 365),
              time('check_in_time', 'Check-in time'),
              time('check_out_time', 'Check-out time'),
            ],
            area(
              'highlights',
              'Highlights, up to 10 lines',
              500,
              min: 0,
              lines: 3,
            ),
            const Text(
              'The owner must select ready photos and confirm the price before publication.',
            ),
            NativeDecision('Save listing draft', (key) async {
              if (!form.currentState!.validate()) {
                throw const GatewayError(422, 'MISSING_FIELDS');
              }
              form.currentState!.save();
              await widget.submit(listingCopy(data), key);
            }, widget.done),
          ],
        ),
      ),
    ],
  );
}

String? listingPriceId(Json row) {
  final pricing = row['pricing'];
  if (pricing is! Json ||
      pricing['pricing_version_id'] is! String ||
      pricing['base_amount_minor'] is! int ||
      pricing['currency'] is! String ||
      !RegExp(r'^[A-Z]{3}$').hasMatch(pricing['currency'])) {
    return null;
  }
  final id = pricing['pricing_version_id'] as String;
  return id.isEmpty ? null : id;
}

class ListingSummary extends StatelessWidget {
  const ListingSummary(this.row, {super.key});
  final Json row;
  @override
  Widget build(BuildContext context) {
    final p = listingPriceId(row) == null ? null : row['pricing'] as Json;
    final facts = row['details'],
        media = row['media'],
        availability = row['availability'];
    return Card(
      child: Padding(
        padding: const EdgeInsets.all(14),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            if (row['transaction_type'] is String)
              Text(
                title(row['transaction_type']),
                style: Theme.of(context).textTheme.titleMedium,
              ),
            if (p == null)
              const Text('Awaiting owner pricing')
            else ...[
              _fact(
                "Base price · ${title(p['base_period'] ?? '')}",
                minorAmount(p['base_amount_minor'], p['currency']),
              ),
              if (p['deposit_amount_minor'] is int)
                _fact(
                  "Deposit",
                  minorAmount(p['deposit_amount_minor'], p['currency']),
                ),
              if (p['payment_cycle'] is String)
                _fact('Payment cycle', title(p['payment_cycle'])),
              for (final f in (p['fees'] as List? ?? []).whereType<Json>())
                _fact(
                  "${f['label'] ?? title(f['category'] ?? 'Fee')} · ${f['mandatory'] == true ? 'Required' : 'Optional'} · ${title(f['frequency'] ?? '')}",
                  f['calculation'] == 'FIXED' && f['amount_minor'] is int
                      ? minorAmount(f['amount_minor'], p['currency'])
                      : f['calculation'] == 'PERCENT_OF_BASE' &&
                            f['rate_bps'] is int
                      ? "${f['rate_bps'] / 100}% of base price"
                      : 'Check charge with owner',
                ),
            ],
            if (availability is Json && availability['status'] is String)
              _fact('Availability', title(availability['status'])),
            if (media is List)
              _fact(
                'Ready media',
                media
                    .whereType<Json>()
                    .where((e) => e['media_status'] == 'READY')
                    .length,
              ),
            if (facts is Json && facts['min_term_months'] is int)
              _fact("Minimum term", "${facts['min_term_months']} months"),
            if (facts is Json && facts['furnishing'] is String)
              _fact('Furnishing', title(facts['furnishing'])),
          ],
        ),
      ),
    );
  }
}

class RepairUpdates extends StatelessWidget {
  const RepairUpdates(this.r, {super.key});
  final Json r;
  @override
  Widget build(BuildContext context) {
    final job = r['job'], warranty = r['warranty'];
    return Column(
      children: [
        if (r['priority'] is String) _fact('Priority', title(r['priority'])),
        if (r['responsibility'] is String)
          _fact('Responsibility', title(r['responsibility'])),
        if (job is Json) ...[
          _fact('Assigned work', title(job['status'])),
          _fact(
            title(job['payment_collection']),
            minorAmount(job['amount_minor'], job['currency']),
          ),
          _fact('Rework requests', job['rework_count'].toString()),
          if (job['payment_status'] is String)
            _fact(
              'Payment · ${title(job['payment_status'])}',
              minorAmount(job['paid_minor'], job['currency']),
            )
          else
            const Text('Payment has not been confirmed.'),
          if (job['events'] is List && (job['events'] as List).isNotEmpty)
            ExpansionTile(
              title: const Text('Recent work updates'),
              initiallyExpanded: r['status'] == 'COMPLETION_REVIEW',
              children: [
                for (final e in (job['events'] as List).whereType<Json>())
                  ListTile(
                    title: Text(title(e['event_type'])),
                    subtitle: Text(
                      [
                        '${title(e['source'])} · ${when(e['occurred_at'])}',
                        if (e['note'] != null) e['note'],
                        if ((e['evidence_media_ids'] as List).isNotEmpty)
                          'Evidence files · ${(e['evidence_media_ids'] as List).length}',
                      ].join('\n'),
                    ),
                  ),
              ],
            ),
        ],
        if (warranty is Json)
          _fact(
            'Workmanship warranty',
            '${title(warranty['status'])} · ${warranty['starts_on']} – ${warranty['ends_on']}',
          ),
      ],
    );
  }
}

const estateTermLabels = {
  "permitted_uses": "Permitted uses",
  "lease_type": "Lease type",
  "max_lease_years": "Maximum lease in years",
  "restoration_required": "Restoration required",
  "restoration_terms": "Restoration terms",
  "sublease_allowed": "Sublease allowed",
  "access_rights": "Access rights",
  "environmental_restrictions": "Environmental restrictions",
  "zoning_class": "Zoning class",
  "floor_area_sqm": "Floor area in m²",
  "parking_spaces": "Parking spaces",
  "facilities": "Facilities",
  "fit_out_allowed": "Fit-out allowed",
  "max_fit_out_days": "Maximum fit-out days",
  "max_rent_free_months": "Maximum rent-free months",
  "signage_allowed": "Signage allowed",
  "subletting_allowed": "Subletting allowed",
  "service_charge_by": "Service charges paid by",
  "insurance_by": "Insurance paid by",
  "repairs_by": "Repairs paid by",
};

class EstateTerms extends StatelessWidget {
  const EstateTerms(this.record, {super.key});
  final Json record;
  @override
  Widget build(BuildContext context) {
    final terms = record['terms'];
    if (record['record'] == 'LETTER_OF_INTENT') {
      return Column(
        children: [
          _fact('Negotiation round', record['current_round']),
          if (record['respond_by'] is String)
            _fact('Respond by', when(record['respond_by'])),
          _fact('Listing reference', record['listing_id']),
        ],
      );
    }
    if (terms is! Json) return const SizedBox.shrink();
    final obligations = [
      for (final key in ['obligations', 'development_obligations'])
        if (terms[key] is List) ...(terms[key] as List).whereType<Json>(),
    ];
    return Column(
      children: [
        _fact('Version', record['version_no']),
        if (record['created_at'] is String)
          _fact('Recorded', when(record['created_at'])),
        _fact('Parcel', record['parcel_id']),
        _fact('Unit', record['unit_id']),
        for (final item in estateTermLabels.entries)
          if (terms[item.key] != null)
            _fact(item.value, _value(terms[item.key])),
        for (final o in obligations)
          if (o['description'] is String)
            Card(
              child: ListTile(
                title: Text(o['description']),
                subtitle: Text(
                  [
                    if (o['responsible'] is String) title(o['responsible']),
                    if (o['first_due'] is String) 'First due ${o['first_due']}',
                    if (o['recurrence_months'] is int)
                      'Every ${o['recurrence_months']} months',
                    if (o['deadline_months'] is int)
                      'Within ${o['deadline_months']} months',
                  ].join(' · '),
                ),
              ),
            ),
      ],
    );
  }

  String _value(dynamic v) {
    if (v is bool) return v ? 'Yes' : 'No';
    if (v is List) return v.whereType<String>().join(', ');
    if (v is String && RegExp(r'^[A-Z_]+$').hasMatch(v)) return title(v);
    return v.toString();
  }
}

class SourceReceipt extends StatelessWidget {
  const SourceReceipt(this.record, {super.key});
  final Json record;
  @override
  Widget build(BuildContext context) {
    final r = record;
    final deposit = r['kind'] == 'DEPOSIT';
    final currency = r['currency'];
    final readback = r['payment_readback'];
    return Column(
      children: [
        if (r.containsKey('payment_readback')) ...[
          if (currency is String && r['settled_minor'] is int)
            _fact(
              deposit ? 'Funded' : 'Paid',
              minorAmount(r['settled_minor'], currency),
            ),
          if (deposit && currency is String && r['released_minor'] is int)
            _fact('Released', minorAmount(r['released_minor'], currency)),
          _fact(
            'Payment status',
            readback is String && readback.isNotEmpty
                ? title(readback)
                : 'No payment update yet',
          ),
        ],
        if (r['action'] is String) _fact('Supply activity', title(r['action'])),
        for (final entry in const {
          'starts_at': 'Starts',
          'ends_at': 'Ends',
          'closed_at': 'Closed',
          'observed_at': 'Observed',
          'last_checked_at': 'Last checked',
          'expires_at': 'Access expires',
        }.entries)
          if (r[entry.key] is String && DateTime.tryParse(r[entry.key]) != null)
            _fact(entry.value, when(r[entry.key])),
      ],
    );
  }
}
