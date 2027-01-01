import 'dart:convert';
import 'dart:async';
import 'dart:math';
import 'dart:typed_data';
import 'package:dio/dio.dart';
import 'package:flutter/material.dart';
import 'package:intl/intl.dart';
import 'gateway.dart';
import 'models.dart';
import 'session_controller.dart';
import 'security_proof.dart';

part 'supplier_visit.dart';
part 'tender.dart';
part 'supplier_expense.dart';

class Supply extends StatefulWidget {
  const Supply({
    super.key,
    required this.workspace,
    required this.api,
    required this.session,
  });
  final Workspace workspace;
  final Gateway api;
  final SessionController session;
  @override
  State<Supply> createState() => _SupplyState();
}

String _money(int n) =>
    'NGN ${NumberFormat.decimalPattern("en_NG").format(n ~/ 100)}.${(n % 100).toString().padLeft(2, "0")}';
String _when(String v) =>
    DateFormat.yMMMd().add_jm().format(DateTime.parse(v).toLocal());
String _words(String s) => s.replaceAll('_', ' ').toLowerCase();
const names = {
  'SUPPLY_SERVICE': 'Artisan request',
  'SUPPLY_PURCHASE': 'Material purchase',
  'SUPPLY_RENTAL': 'Equipment hire',
  'SUPPLY_RETURN': 'Return or warranty',
};
const actions = {
  'AUTHORIZE': 'Authorise order',
  'ACCEPT_QUOTE': 'Accept quote',
  'ACCEPT': 'Accept delivery or remedy',
  'DISPUTE': 'Dispute',
  'CANCEL': 'Cancel reservation',
  'CONFIRM_RENTAL': 'Confirm rental',
  'RETURN_RENTAL': 'Record equipment return',
  'SYNC': 'Send and reconcile',
  'GRANT': 'Share order status',
  'REVOKE': 'Revoke status access',
};

Map<String, String> supplyChoices(InboxRow o) {
  final decisions = <String, String>{};
  if (o['direct'] == false && o['action'] != 'SUPPLY_RETURN') {
    final old = o['handover'];
    if (old != null) decisions['REVOKE'] = o['digest'];
    if (old == null ||
        !DateTime.parse(old['expires_at']).isAfter(DateTime.now())) {
      decisions['GRANT'] = o['digest'];
    }
  }
  if (o['pending'] != null) return decisions;
  final p = o['provider'],
      t = o['terms'],
      now = DateTime.now(),
      open = DateTime.parse(t['deadline']).isAfter(now);
  if (o['direct'] == true && o['state'] == 'PENDING' && open) {
    decisions['AUTHORIZE'] = o['digest'];
  }
  if (p == null) return decisions;
  final q = p['quote'],
      i = p['invoice'],
      pay = o['payment'],
      state = p['state'];
  if (state == 'QUOTED' &&
      q != null &&
      open &&
      q['total_minor'] > 0 &&
      q['total_minor'] <= t['amount_minor'] &&
      DateTime.parse(q['valid_until']).isAfter(now)) {
    decisions['ACCEPT_QUOTE'] = q['digest'];
  }
  final d = (p['deliveries'] as List?)?.firstOrNull;
  final remedy = (p['claim_history'] as List?)?.lastOrNull;
  if (state == 'DISPATCHED' && d != null && d['decision'] == null ||
      ['CLAIM_OFFERED', 'CLAIM_DECLINED'].contains(state) && remedy != null) {
    decisions['ACCEPT'] = decisions['DISPUTE'] = (state == 'DISPATCHED'
        ? d
        : remedy)['digest'];
  }
  if (d == null &&
      (state == 'RESERVED' ||
          o['action'] == 'SUPPLY_RENTAL' && state == 'HELD' && i == null)) {
    decisions['CANCEL'] = o['digest'];
  }
  if (i?['rental'] != null) {
    if (['OUT', 'OVERDUE', 'BREAKDOWN'].contains(state)) {
      decisions['RETURN_RENTAL'] = i['digest'];
    }
    if (state == 'PAYMENT_PENDING' &&
        o['payment_approval_id'] != null &&
        o['payment_digest'] == i['digest'] &&
        DateTime.parse(t['starts_at']).isAfter(now) &&
        pay?['funding_confirmed'] == true &&
        pay['amount_minor'] == t['amount_minor'] &&
        pay['state'] == 'VERIFIED_SUCCESS' &&
        pay['review_required'] != true &&
        pay['refunded_minor'] == 0 &&
        pay['reversed_minor'] == 0 &&
        pay['allocation']?['released_minor'] == 0 &&
        pay['allocation']['seller_minor'] ==
            i['rental']['rent_minor'] - i['fee_minor']) {
      decisions['CONFIRM_RENTAL'] = i['digest'];
    }
  }
  return decisions;
}

class _SupplyState extends State<Supply> with WidgetsBindingObserver {
  CompanyApprovalTerms? expense;
  bool expenseConsent = false;
  _QuoteDesk? quotes;
  bool visiting = false;
  InboxRow? visit, feedback;
  Uint8List? bytes;
  CancelToken? transfer;
  Timer? hide;
  VisitTask? task;
  String? code, secret, parent;
  void update(VoidCallback fn) => setState(fn);
  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state != AppLifecycleState.resumed && mounted) {
      setState(hidePrivate);
    }
  }

  Gateway get api => widget.api;
  SessionController get session => widget.session;
  bool get active => mounted && session.current == widget.workspace;
  bool get business => widget.workspace.kind == WorkspaceKind.business;
  final scroll = ScrollController();
  final fields = <String, TextEditingController>{};
  final previous = <String?>[], history = <String?>[];
  InboxAccess? access;
  InboxPage? sites;
  InboxProperty? selected;
  SupplySite get site => SupplySite(access!, selected!);
  SupplyPage? page;
  SupplyList list = SupplyList.orders;
  InboxRow? order, entry, payment;
  String? error,
      message,
      after,
      cursor,
      choice,
      digest,
      draft,
      claim,
      signature,
      intent;
  String query = '', region = '';
  bool busy = false, proof = false, consent = false;
  DateTime? start, deadline;
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (active) load();
    });
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    hidePrivate();
    for (final c in fields.values) {
      c.dispose();
    }
    scroll.dispose();
    super.dispose();
  }

  void top() {
    if (scroll.hasClients) scroll.jumpTo(0);
  }

  void clear() {
    hidePrivate();
    expense = null;
    expenseConsent = false;
    task = null;
    secret = parent = null;
    for (final c in fields.values) {
      c.clear();
    }
    proof = consent = false;
    error = message = choice = digest = draft = claim = null;
    entry = payment = null;
    deadline = start = null;
    top();
  }

  Future<T> account<T>(Future<T> Function(Session) action) async {
    final v = await session.canonicalRequest(action);
    if (!active || v == null) throw session.problem ?? Problem.denied;
    return v;
  }

  Future<void> run(Future<void> Function() work) async {
    if (busy || !active) return;
    setState(() {
      busy = true;
      message = error = null;
    });
    try {
      await session.waitUntilIdle();
      if (!active) return;
      final m = business
          ? await account((s) => api.myAuthority(s, widget.workspace))
          : null;
      access = InboxAccess(widget.workspace, m);
      if (selected != null) {
        site.guard();
        if (!site.read && (order != null || draft != null || quotes != null)) {
          throw Problem.denied;
        }
      }
      await work();
    } catch (e) {
      if (!active) return;
      if (e == Problem.denied || e == Problem.revoked) {
        clear();
        order = null;
        visiting = false;
        quotes = null;
        visit = feedback = null;
        page = null;
        sites = null;
        selected = null;
        access = null;
      }
      if (e == Problem.stepUp) proof = true;
      error = e is Problem
          ? e.message
          : 'Unable to check supplier records. Refresh and try again.';
    } finally {
      if (active) {
        setState(() => busy = false);
        top();
      }
    }
  }

  Future<void> load([String? next]) {
    selected = null;
    return run(() async {
      clear();
      sites = null;
      page = null;
      order = null;
      final result = await session.scopedRequest(
        widget.workspace,
        (s) => api.supplySites(s, access!, next),
      );
      if (!active || result == null) throw session.problem ?? Problem.denied;
      sites = result;
      after = next;
    });
  }

  Future<void> browse([String? next]) => run(() async {
    clear();
    page = null;
    order = null;
    cursor = next;
    page = await account(
      (s) =>
          api.supplyPage(s, site, list, cursor: next, q: query, region: region),
    );
  });
  Future<void> read(String id, {bool paid = false}) => run(() async {
    if (!uuidV7.hasMatch(id)) throw Problem.invalid;
    final data = await account(
      (s) => api.supplyOrder(s, site, id, payment: paid),
    );
    clear();
    if (paid) {
      payment = data;
    } else {
      order = data;
    }
  });
  Future<void> confirm(String method, String code, String? challenge) =>
      run(() async {
        final ok = await account(
          (s) => api.confirmAccountProof(s, method, code, challenge: challenge),
        );
        if (!ok) throw Problem.invalid;
        proof = consent = false;
        message =
            'Security confirmed. Check the details before submitting again.';
      });
  void prepare(String type, {InboxRow? item, String? delivery}) {
    setState(() {
      clear();
      draft = type;
      entry = item;
      claim = delivery;
    });
  }

  Future<void> date(bool first, {int? material}) async {
    final now = DateTime.now(),
        initial =
            (material != null
                ? quotes?.dates[material]
                : first
                ? start
                : deadline) ??
            now.add(Duration(days: first ? 3 : 1));
    final d = await showDatePicker(
      context: context,
      initialDate: initial,
      firstDate: now,
      lastDate: now.add(
        Duration(
          days: first
              ? 365
              : choice == 'GRANT'
              ? 90
              : 30,
        ),
      ),
    );
    if (!mounted || !active || d == null) return;
    final time = await showTimePicker(
      context: context,
      initialTime: TimeOfDay.fromDateTime(initial),
    );
    if (!active || time == null) return;
    setState(() {
      consent = false;
      final value = DateTime(d.year, d.month, d.day, time.hour, time.minute);
      if (material != null) {
        quotes?.dates[material] = value;
      } else if (first) {
        start = value;
      } else {
        deadline = value;
      }
    });
  }

  String v(String key) => fields[key]?.text.trim() ?? '';
  String ref(String key) {
    if (!uuidV7.hasMatch(v(key))) throw Problem.invalid;
    return v(key);
  }

  int number(String key, {int low = 1, int high = 9000000000000000}) {
    final n = int.tryParse(v(key));
    if (n == null || n < low || n > high) throw Problem.invalid;
    return n;
  }

  int amount(String key) {
    final text = v(key);
    if (!RegExp(r'^[0-9]{1,14}([.][0-9]{1,2})?$').hasMatch(text)) {
      throw Problem.invalid;
    }
    final parts = text.split('.');
    final n =
        int.parse(parts.first) * 100 +
        (parts.length == 1 ? 0 : int.parse(parts.last.padRight(2, '0')));
    if (!SupplySite.validAmount(n)) throw Problem.invalid;
    return n;
  }

  InboxRow proposal() {
    final now = DateTime.now(), r = entry, o = order;
    if (deadline == null ||
        !deadline!.isAfter(now) ||
        deadline!.isAfter(now.add(const Duration(days: 30)))) {
      throw Problem.invalid;
    }
    final total = claim == null ? amount('amount') : 0;
    final data = <String, dynamic>{
      'listing_id':
          r?['id'] ??
          r?['listing_id'] ??
          (claim != null ? o!['terms']['listing_id'] : ref('listing')),
      'listing_version':
          r?['version'] ??
          r?['listing_version'] ??
          (claim != null ? o!['provider']['version'] : number('revision')),
      'currency': 'NGN',
      'amount_minor': total,
      'deadline': deadline!.toUtc().toIso8601String(),
      if (claim != null && o!['terms']['unit_id'] != null)
        'unit_id': o['terms']['unit_id'],
      if (claim == null && v('unitId').isNotEmpty) 'unit_id': ref('unitId'),
    };
    if (claim == null && total == 0) throw Problem.invalid;
    if (draft == 'SUPPLY_SERVICE' || claim != null) {
      if (v('scope').length < 5 || utf8.encode(v('scope')).length > 500) {
        throw Problem.invalid;
      }
      data['scope'] = v('scope');
      if (claim != null) {
        data.addAll({
          'original_command_id': o!['id'],
          'claim_kind': v('claim'),
          'delivery_digest': claim,
        });
      } else {
        if (v('type').length < 2 || v('area').length < 2) throw Problem.invalid;
        data.addAll({'property_type': v('type'), 'region': v('area')});
      }
    } else {
      final tax = amount('tax');
      if (tax >= total) throw Problem.invalid;
      if (draft == 'SUPPLY_PURCHASE') {
        final qty = v('quantity');
        if (!RegExp(r'^(0|[1-9][0-9]{0,17})(\.[0-9]{1,6})?$').hasMatch(qty) ||
            !RegExp('[1-9]').hasMatch(qty)) {
          throw Problem.invalid;
        }
        data.addAll({
          'variant_id': r!['variant_id'] ?? ref('variant'),
          'unit': r['unit'],
          'quantity': qty,
          'goods_tax_minor': tax,
          'wholesale_price_book_id': ?r['wholesale_price_book_id'],
        });
      } else {
        final t = r!['terms'];
        if (start == null ||
            !start!.isAfter(deadline!) ||
            !start!.isBefore(now.add(const Duration(days: 365))) ||
            !DateTime.parse(r['inspected_until']).isAfter(start!) ||
            total <= t['deposit_minor'] + tax) {
          throw Problem.invalid;
        }
        data.addAll({
          'duration_units': number(
            'duration',
            low: t['minimum_units'],
            high: t['maximum_units'],
          ),
          'rental_deposit_minor': t['deposit_minor'],
          'rental_tax_minor': tax,
          'starts_at': start!.toUtc().toIso8601String(),
        });
      }
    }
    return {
      'action': draft,
      'terms': data,
      if (business) ...{
        'budget_id': ref('budget'),
        'budget_line_no': number('line'),
      },
    };
  }

  Future<void> submit() => run(() async {
    if (!consent || proof) return;
    final key = choice;
    if (['CANCEL', 'DISPUTE', 'RETURN_RENTAL'].contains(key) &&
        v('reason').length < 5) {
      throw Problem.invalid;
    }
    final body = draft != null
        ? proposal()
        : <String, dynamic>{
            'action': key,
            'digest': digest,
            if (v('reason').isNotEmpty) 'reason': v('reason'),
            if (key == 'RETURN_RENTAL')
              'usage_minutes': number('usage', low: 0),
            if (business && ['AUTHORIZE', 'ACCEPT_QUOTE'].contains(key))
              'approval_id': ref('approval'),
          };
    if (key == 'GRANT') {
      if (deadline == null ||
          !deadline!.isAfter(DateTime.now()) ||
          deadline!.isAfter(DateTime.now().add(const Duration(days: 90)))) {
        throw Problem.invalid;
      }
      body['target'] = {
        'assignment_id': ref('assignment'),
        'manager_id': ref('manager'),
        'permission_version': number('permission'),
        'expires_at': deadline!.toUtc().toIso8601String(),
      };
    } else if (key == 'REVOKE') {
      body['target'] = order!['handover'];
    }
    final sig = jsonEncode([
      site.place.source,
      order?['id'],
      order?['version'],
      body,
    ]);
    if (signature != sig) {
      signature = sig;
      intent = api.newIntent();
    }
    final result = await account(
      (s) => draft != null
          ? api.supplyCreate(s, site, body, intent!)
          : api.supplyOrder(
              s,
              site,
              order!['id'],
              before: order,
              command: body,
              intent: intent,
            ),
    );
    clear();
    signature = intent = null;
    order = result;
  });
  Widget field(String key, String label, {bool numeric = false, int? max}) =>
      TextField(
        key: ValueKey(key),
        enabled: !busy,
        controller: fields.putIfAbsent(key, () => TextEditingController()),
        keyboardType: numeric
            ? const TextInputType.numberWithOptions(decimal: true)
            : TextInputType.text,
        maxLength: max,
        decoration: InputDecoration(labelText: label),
        onChanged: (_) {
          if (consent) setState(() => consent = false);
        },
      );
  Widget select(String key, String label, Map<String, String> options) {
    final c = fields.putIfAbsent(key, () => TextEditingController());
    if (c.text.isEmpty && options.isNotEmpty) c.text = options.keys.first;
    return DropdownButtonFormField<String>(
      key: ValueKey(key),
      initialValue: options.containsKey(c.text) ? c.text : null,
      isExpanded: true,
      decoration: InputDecoration(labelText: label),
      items: [
        for (final e in options.entries)
          DropdownMenuItem(
            value: e.key,
            child: Text(e.value, overflow: TextOverflow.ellipsis),
          ),
      ],
      onChanged: busy
          ? null
          : (s) => setState(() {
              c.text = s ?? '';
              consent = false;
            }),
    );
  }

  Widget button(String text, VoidCallback onTap) =>
      OutlinedButton(onPressed: busy ? null : onTap, child: Text(text));
  Widget title(String text) =>
      Text(text, style: Theme.of(context).textTheme.titleLarge);
  List<Widget> form() {
    final r = entry;
    return [
      if (draft != null) ...[
        title(names[draft]!),
        if (r != null) Text(r['title'] ?? r['name']),
        if (r == null && claim == null) ...[
          field('listing', 'Service listing reference'),
          field('revision', 'Listing revision', numeric: true),
        ],
        if (draft == 'SUPPLY_SERVICE') ...[
          if (r == null) ...[
            field('type', 'Property type', max: 50),
            field('area', 'Service region', max: 32),
          ] else ...[
            select('type', 'Property type', {
              for (final type in r['property_type']) type: type,
            }),
            select('area', 'Service region', {
              for (final area in r['service_areas']) area: area,
            }),
          ],
          field('scope', 'Work requested', max: 500),
        ],
        if (draft == 'SUPPLY_PURCHASE') ...[
          if (r!['variant_id'] == null)
            select('variant', 'Stock option', {
              for (final v in r['variants'])
                if (v['in_stock'] == true)
                  v['id']: '${v["label"]} · ${_money(v["price_minor"])}',
            }),
          field('quantity', 'Quantity in ${r["unit"]}', numeric: true),
          field('tax', 'Included tax (NGN)', numeric: true),
        ],
        if (draft == 'SUPPLY_RENTAL') ...[
          Text(
            '${_money(r!["terms"]["rate_minor"])} per ${r["terms"]["rate_unit"]} · Deposit ${_money(r["terms"]["deposit_minor"])}',
          ),
          button(
            start == null
                ? 'Choose hire start'
                : 'Starts ${_when(start!.toIso8601String())}',
            () => date(true),
          ),
          field(
            'duration',
            'Duration in ${r["terms"]["rate_unit"]}',
            numeric: true,
          ),
          field('tax', 'Included tax (NGN)', numeric: true),
        ],
        if (claim != null) ...[
          select('claim', 'Remedy', {
            'RETURN': 'Return',
            'WARRANTY': 'Warranty',
          }),
          field('scope', 'Issue with delivery', max: 500),
        ] else ...[
          field(
            'amount',
            draft == 'SUPPLY_SERVICE'
                ? 'Maximum spend (NGN)'
                : 'Total with tax and deposit (NGN)',
            numeric: true,
          ),
          field('unitId', 'Property unit reference (optional)'),
        ],
        button(
          deadline == null
              ? 'Choose deadline within 30 days'
              : 'Deadline ${_when(deadline!.toIso8601String())}',
          () => date(false),
        ),
        if (business) ...[
          field('budget', 'Active budget reference'),
          field('line', 'Budget line', numeric: true),
        ],
        const Text(
          'A proposal needs separate approval and submission. It does not pay or grant entry.',
        ),
      ] else ...[
        title(actions[choice]!),
        Text(
          choice == 'GRANT'
              ? 'Share status only after the previous appointment ends. Prices, private evidence and approval rights stay private.'
              : choice == 'REVOKE'
              ? 'End status access for this replacement assignment.'
              : choice == 'SYNC'
              ? 'Send this request or pending decision to the supplier. This can reserve stock or equipment and request allocation of an already funded payment.'
              : 'Check this revision before confirming. The supplier receives your decision when you send and reconcile.',
        ),
        if (choice == 'GRANT') ...[
          field('manager', 'Replacement manager reference'),
          field('assignment', 'New assignment reference'),
          field('permission', 'Permission revision', numeric: true),
          button(
            deadline == null
                ? 'Share until (within 90 days)'
                : 'Share until ${_when(deadline!.toIso8601String())}',
            () => date(false),
          ),
        ],
        if (business && ['AUTHORIZE', 'ACCEPT_QUOTE'].contains(choice))
          field('approval', 'Commercial expense approval'),
        if (['CANCEL', 'DISPUTE', 'RETURN_RENTAL'].contains(choice))
          field('reason', 'Decision reason', max: 500),
        if (choice == 'RETURN_RENTAL')
          field('usage', 'Usage in minutes', numeric: true),
      ],
      CheckboxListTile(
        value: consent,
        onChanged: busy ? null : (v) => setState(() => consent = v ?? false),
        title: const Text('I have checked the property and supplier terms.'),
      ),
      FilledButton(
        onPressed: busy || !consent || proof ? null : submit,
        child: Text(
          draft != null
              ? 'Submit proposal'
              : 'Confirm ${actions[choice]!.toLowerCase()}',
        ),
      ),
      button('Back without submitting', () => setState(clear)),
    ];
  }

  List<Widget> details(InboxRow o) {
    final t = o['terms'],
        p = o['provider'],
        i = p?['invoice'],
        q = p?['quote'],
        pay = payment ?? o['payment'];
    return [
      title('${names[o["action"]]} · ${_words(o["state"])}'),
      SelectableText(
        '${o["direct"] ? "Direct order" : "Manager order"} · ${o["id"]}',
      ),
      Text('Requested amount · ${_money(t["amount_minor"])}'),
      SelectableText(
        'Listing ${t["listing_id"]} · Revision ${t["listing_version"]}',
      ),
      if (o['budget_id'] != null) SelectableText('Budget · ${o["budget_id"]}'),
      if (t['unit_id'] != null) SelectableText('Unit · ${t["unit_id"]}'),
      if (t['scope'] != null)
        Text(
          '${t["property_type"] ?? ""} ${t["region"] ?? ""} · ${t["scope"]}',
        ),
      if (t['variant_id'] != null)
        SelectableText(
          '${t["quantity"]} ${t["unit"]} · Variant ${t["variant_id"]} · Tax ${_money(t["goods_tax_minor"] ?? 0)}',
        ),
      if (t['wholesale_price_book_id'] != null)
        SelectableText('Wholesale book · ${t["wholesale_price_book_id"]}'),
      if (t['starts_at'] != null)
        Text(
          'From ${_when(t["starts_at"])} · ${t["duration_units"]} units · Deposit ${_money(t["rental_deposit_minor"] ?? 0)} · Tax ${_money(t["rental_tax_minor"] ?? 0)}',
        ),
      if (choice == null &&
          site.canRequestExpense &&
          supplyChoices(
            o,
          ).keys.any((k) => k == 'AUTHORIZE' || k == 'ACCEPT_QUOTE') &&
          t['amount_minor'] > 0)
        expensePanel(SupplyExpense.order(o)),
      if (t['rfq'] != null)
        Text(
          'Quote request ${t["rfq"]["request_id"]} · Bid ${t["rfq"]["bid_id"]} · Revision ${t["rfq"]["bid_version"]}',
        ),
      if (t['claim_kind'] != null)
        SelectableText(
          '${t["claim_kind"]} · Original order ${t["original_command_id"]}',
        ),
      Text('Deadline · ${_when(t["deadline"])}'),
      Text(
        o['observed_at'] == null
            ? p == null
                  ? 'No supplier receipt yet.'
                  : 'Supplier receipt available. Check time unavailable.'
            : 'Last checked with supplier · ${_when(o["observed_at"])}',
      ),
      if (o['handover'] != null) ...[
        title('Replacement manager'),
        SelectableText(
          'Manager · ${o["handover"]["manager_id"]}\nAssignment · ${o["handover"]["assignment_id"]}',
        ),
        Text(
          'Permission revision ${o["handover"]["permission_version"]} · Ends ${_when(o["handover"]["expires_at"])}',
        ),
      ],
      if (o['pending'] != null)
        Text('Waiting to send · ${_words(o["pending"]["action"])}'),
      if (q != null) ...[
        title('Artisan quote · ${_money(q["total_minor"])}'),
        Text('${q["assessment"]} · ${q["scope"]}'),
        Text(
          'Starts ${_when(q["starts_at"])} · ${q["duration_minutes"]} minutes',
        ),
        for (final l in q['lines'])
          Text(
            '${l["description"]} · ${l["quantity"]} ${l["unit"]} × ${_money(l["unit_minor"])}',
          ),
        Text(
          'Exclusions · ${q["exclusions"]}\nWarranty · ${q["warranty_terms"]}\nOffer ends · ${_when(q["valid_until"])}',
        ),
      ],
      if (p?['remaining'] != null)
        Text('Remaining · ${p["remaining"]} ${t["unit"]}'),
      for (final d in p?['deliveries'] ?? []) ...[
        Text(
          '${d["reference"]} · ${d["quantity"]} ${t["unit"]} · ${_when(d["dispatched_at"])} · ${d["decision"] ?? "Awaiting decision"} ${d["reason"] ?? ""}',
        ),
        if (choice == null &&
            site.create &&
            o['state'] == 'ACCEPTED' &&
            o['action'] == 'SUPPLY_PURCHASE' &&
            p['deliveries'][0] == d &&
            d['decision'] == 'ACCEPT')
          button(
            'Request return or warranty',
            () => prepare('SUPPLY_RETURN', delivery: d['digest']),
          ),
      ],
      for (final c in p?['claim_history'] ?? [])
        Text(
          '${_when(c["at"])} · ${c["action"]} · ${c["state"]} ${c["reference"] ?? ""} ${c["reason"] ?? ""}',
        ),
      if (i != null) ...[
        title('Invoice · ${_money(i["amount_minor"])}'),
        Text(
          'Included tax ${_money(i["tax_minor"])} · Supplier fee ${_money(i["fee_minor"])} · Expires ${_when(i["expires_at"])}',
        ),
        if (pay == null)
          const Text(
            'No beneficiary identity for payment review. Checkout is unavailable here.',
          ),
      ],
      if (pay != null) ...[
        title('Payment · ${_words(pay["state"])}'),
        SelectableText('${pay["intent_id"]} · ${_money(pay["amount_minor"])}'),
        Text(
          '${pay["funding_confirmed"] ? "Funding confirmed" : "Funding unconfirmed"} · Settlement ${pay["settlement_state"]} ${pay["review_required"] == true ? " · Review required" : ""}',
        ),
        Text(
          'Refunded ${_money(pay["refunded_minor"])} · Reversed ${_money(pay["reversed_minor"])}',
        ),
        if (pay['allocation'] != null)
          Text(
            'Allocated to seller ${_money(pay["allocation"]["seller_minor"])} · Released ${_money(pay["allocation"]["released_minor"])}',
          ),
        button('Check payment status', () => read(o['id'], paid: true)),
      ],
      button('Refresh order', () => read(o['id'])),
      if (choice == null) ...[
        if (site.write &&
            o['action'] == 'SUPPLY_SERVICE' &&
            o['state'] == 'ACCEPTED' &&
            o['pending'] == null &&
            p?['booking_id'] != null)
          button(
            'Manage visit',
            () => update(() {
              clear();
              visiting = true;
              visit = feedback = null;
            }),
          ),
        if (site.approve)
          for (final c in supplyChoices(o).entries)
            button(
              actions[c.key]!,
              () => setState(() {
                clear();
                choice = c.key;
                digest = c.value;
              }),
            ),
        if (site.write &&
            o['state'] != 'PENDING' &&
            (o['direct'] == true || p != null))
          button(
            'Send and reconcile',
            () => setState(() {
              clear();
              choice = 'SYNC';
            }),
          ),
        button('Back to supplies', () => browse(cursor)),
      ],
    ];
  }

  List<Widget> catalogue(InboxRow r) {
    final rates = r['terms'];
    return [
      const Divider(),
      title(r['title'] ?? r['name']),
      Text(r['region'] ?? r['service_areas']?.join(' · ') ?? ''),
      for (final key in [
        'description',
        'scope',
        'delivery_terms',
        'return_terms',
        'warranty_terms',
        'materials',
        'booking_conditions',
        'exclusions',
      ])
        if (r[key] != null && r[key] != '') Text(r[key]),
      if (r['vendor_ref'] != null)
        SelectableText('Supplier reference · ${r["vendor_ref"]}'),
      if (r['price_model'] != null)
        Text(
          '${_words(r["price_model"])} ${r["rate_minor"] > 0 ? _money(r["rate_minor"]) : ""}',
        ),
      for (final v in r['variants'] ?? [])
        Text(
          '${v["label"]} · ${_money(v["price_minor"])} / ${r["unit"]} · ${v["in_stock"] ? "In stock" : "Unavailable"}',
        ),
      if (r['minimum_quantity'] != null)
        Text('Minimum · ${r["minimum_quantity"]} ${r["unit"]}'),
      for (final t in r['tiers'] ?? [])
        Text(
          '${t["through_qty"] == null ? "Above previous tier" : "Up to ${t["through_qty"]}"} · ${_money(t["unit_price_minor"])} / ${r["unit"]}',
        ),
      if (rates != null)
        Text(
          '${_money(rates["rate_minor"])} / ${rates["rate_unit"]} · Deposit ${_money(rates["deposit_minor"])} · Inspected until ${_when(r["inspected_until"])}\n${rates["collection_terms"]}',
        ),
      if (site.create &&
          list != SupplyList.vendors &&
          (list != SupplyList.materials ||
              r['listing_modes'].contains('READY_STOCK') &&
                  r['variants'].any((v) => v['in_stock'] == true)))
        button(
          'Prepare request',
          () => prepare(
            list == SupplyList.hire
                ? 'SUPPLY_RENTAL'
                : list == SupplyList.artists
                ? 'SUPPLY_SERVICE'
                : 'SUPPLY_PURCHASE',
            item: r,
          ),
        ),
    ];
  }

  List<Widget> directory() => [
    button('Other properties', () => load(after)),
    DropdownButtonFormField<SupplyList>(
      initialValue: list,
      key: ValueKey(list),
      decoration: const InputDecoration(labelText: 'Browse'),
      isExpanded: true,
      items: [
        for (final k in SupplyList.values)
          if ((business || !k.companyOnly) && (site.read || k.catalogue))
            DropdownMenuItem(value: k, child: Text(k.title)),
      ],
      onChanged: busy
          ? null
          : (k) {
              if (k == null) return;
              list = k;
              query = region = '';
              history.clear();
              browse();
            },
    ),
    if (list.catalogue) ...[
      field('query', 'Search listings', max: 100),
      field('region', 'Region', max: 50),
      button('Search catalogue', () {
        query = v('query');
        region = v('region');
        history.clear();
        browse();
      }),
      if (query.isNotEmpty || region.isNotEmpty)
        Text('Results for $query · $region'),
    ] else
      ExpansionTile(
        title: const Text('Open an order by reference'),
        children: [
          field('reference', 'Order reference'),
          button('Open order', () => read(v('reference'))),
        ],
      ),
    if (site.read) button('Requests for quotes', () => requests()),
    if (site.create)
      button('Request by service reference', () => prepare('SUPPLY_SERVICE')),
    button('Refresh results', () => browse(cursor)),
    if (page != null) ...[
      if (page!.items.isEmpty)
        Text(
          list.catalogue
              ? 'No published listings match. Try another region or category.'
              : 'No orders on this page.',
        ),
      for (final r in page!.items)
        if (list.catalogue)
          ...catalogue(r)
        else
          ListTile(
            contentPadding: EdgeInsets.zero,
            title: Text('${names[r["action"]]} · ${_words(r["state"])}'),
            subtitle: Text(
              '${r["terms"]["scope"] ?? r["id"]}\n${_money(r["terms"]["amount_minor"])}',
            ),
            trailing: const Icon(Icons.chevron_right),
            onTap: busy ? null : () => read(r['id']),
          ),
      if (history.isNotEmpty)
        button('Previous results', () => browse(history.removeLast())),
      if (page!.next != null)
        button('More results', () {
          history.add(cursor);
          browse(page!.next);
        }),
    ],
  ];
  @override
  Widget build(BuildContext context) {
    final children = <Widget>[
      Text(widget.workspace.title),
      title(selected?.label ?? 'Orders and suppliers'),
      if (busy) const LinearProgressIndicator(),
      if (error != null || message != null)
        Semantics(liveRegion: true, child: Text(error ?? message!)),
      if (proof)
        SecurityProof(session: session, api: api, busy: busy, confirm: confirm),
      if (selected == null) ...[
        const Text(
          'Choose a property to source materials, request an artisan or hire equipment.',
        ),
        button('Refresh properties', () => load(after)),
        if (sites != null) ...[
          if (sites!.items.isEmpty)
            const Text('No accessible properties on this page.'),
          for (final p in sites!.items)
            ListTile(
              leading: const Icon(Icons.inventory_2_outlined),
              title: Text(p.label),
              subtitle: Text(p.source),
              onTap: busy
                  ? null
                  : () {
                      selected = p;
                      history.clear();
                      query = region = '';
                      list = site.read
                          ? SupplyList.orders
                          : SupplyList.materials;
                      browse();
                    },
            ),
          if (previous.isNotEmpty)
            button('Previous properties', () => load(previous.removeLast())),
          if (sites!.next != null)
            button('More properties', () {
              previous.add(after);
              load(sites!.next);
            }),
        ],
      ] else if (quotes != null && access != null)
        ...quoteView(quotes!)
      else if (visiting && access != null && order != null)
        ...visitView()
      else if (access != null) ...[
        if (order == null && draft == null) ...directory(),
        if (order != null && draft == null) ...details(order!),
        if (draft != null || choice != null) ...form(),
      ],
    ];
    return ListView.separated(
      controller: scroll,
      padding: const EdgeInsets.all(20),
      itemCount: children.length,
      itemBuilder: (_, index) => children[index],
      separatorBuilder: (_, _) => const SizedBox(height: 12),
    );
  }
}
