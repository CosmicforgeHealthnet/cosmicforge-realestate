import 'dart:convert';
import 'package:flutter/material.dart';
import 'package:intl/intl.dart';
import 'gateway.dart';
import 'models.dart';
import 'owner_operations.dart';
import 'session_controller.dart';

class Sales extends StatefulWidget {
  const Sales({
    super.key,
    required this.api,
    required this.session,
    required this.workspace,
    required this.picking,
  });
  final Gateway api;
  final SessionController session;
  final Workspace workspace;
  final ValueChanged<bool> picking;
  @override
  State<Sales> createState() => _SaleState();
}

enum _View { register, open, detail, check, end }

class _SaleState extends State<Sales> {
  final scroll = ScrollController();
  final fields = <String, TextEditingController>{};
  final pages = <String>[], sites = <String>[];
  String? filter, next, more, error, note, intent, last, decision;
  String category = 'LEGAL', outcome = 'OPEN';
  _View view = _View.register;
  bool busy = false, blocking = true, confirmed = false;
  List<PersonalSale> sales = [];
  List<OwnerRecord> places = [];
  OwnerRecord? site;
  PersonalSale? sale;
  SaleCheck? item;
  Gateway get api => widget.api;
  Workspace get workspace => widget.workspace;
  bool get active =>
      mounted && widget.session.signedIn && widget.session.current == workspace;
  TextEditingController input(String name) =>
      fields.putIfAbsent(name, () => TextEditingController());
  String value(String name) => input(name).text.trim();
  String label(String s) =>
      s[0] + s.substring(1).replaceAll('_', ' ').toLowerCase();
  String money(PersonalSale v, int amount) {
    final format = NumberFormat.currency(
      locale: 'en_NG',
      name: v.currency,
      symbol: '${v.currency} ',
    );
    final digits = format.decimalDigits ?? 2;
    final raw = amount.toString().padLeft(digits + 1, '0');
    return '${v.currency} ${NumberFormat.decimalPattern("en_NG").format(int.parse(raw.substring(0, raw.length - digits)))}${digits == 0 ? "" : ".${raw.substring(raw.length - digits)}"}';
  }

  String price(PersonalSale s) => s.raw['agreed_price_minor'] != null
      ? 'Agreed · ${money(s, s.raw["agreed_price_minor"])}'
      : s.raw['asking_price_minor'] != null
      ? 'Asking · ${money(s, s.raw["asking_price_minor"])}'
      : 'No asking price recorded';
  String keyFor(Object payload) {
    final text = jsonEncode(payload);
    if (last != text) {
      intent = api.newIntent();
      last = text;
    }
    return intent!;
  }

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (active) {
        register();
      }
    });
  }

  @override
  void dispose() {
    scroll.dispose();
    for (final c in fields.values) {
      c.dispose();
    }
    super.dispose();
  }

  void move(_View target) {
    if (scroll.hasClients) {
      scroll.jumpTo(0);
    }
    for (final c in fields.values) {
      c.clear();
    }
    error = note = decision = null;
    confirmed = false;
    view = target;
    if (target == _View.register || target == _View.open) {
      sale = null;
    }
  }

  Future<T> account<T>(Future<T> Function(Session) action) async {
    if (!active) {
      throw Problem.denied;
    }
    final result = await widget.session.canonicalRequest(action);
    if (result == null || !active) {
      throw widget.session.problem ?? Problem.denied;
    }
    return result;
  }

  Future<void> run(Future<void> Function() task) async {
    if (!active || busy) {
      return;
    }
    setState(() {
      busy = true;
      error = note = null;
    });
    try {
      await widget.session.waitUntilIdle();
      if (!active) {
        return;
      }
      await task();
    } catch (e) {
      if (!active) {
        return;
      }
      if (e == Problem.denied || e == Problem.revoked) {
        move(_View.register);
        sales = [];
        places = [];
        site = null;
        next = null;
      }
      error = e is Problem
          ? e.message
          : 'Check the entered details and try again.';
    } finally {
      if (active) {
        setState(() => busy = false);
        if (scroll.hasClients) {
          scroll.jumpTo(0);
        }
      }
    }
  }

  Future<void> register({
    List<String>? path,
    String? stage,
    bool change = false,
  }) => run(() async {
    final selected = change ? stage : filter;
    final current = path ?? List.of(pages);
    final data = await account(
      (s) => api.salePage(
        s,
        workspace,
        status: selected,
        cursor: current.lastOrNull,
      ),
    );
    move(_View.register);
    filter = selected;
    next = data.cursor;
    sales = data.items;
    pages
      ..clear()
      ..addAll(current);
  });
  Future<void> newSale([List<String> path = const []]) => run(() async {
    final data = await account(
      (s) => api.ownerProperties(s, status: 'ACTIVE', cursor: path.lastOrNull),
    );
    move(_View.open);
    site = null;
    more = data.cursor;
    places = data.items.where((p) => p.status == 'ACTIVE').toList();
    sites
      ..clear()
      ..addAll(path);
    input('currency').text = 'NGN';
  });
  Future<void> read(PersonalSale current) => run(() async {
    final latest = await account((s) => api.readSale(s, workspace, current));
    move(_View.detail);
    sale = latest;
  });
  Future<void> create() => run(() async {
    final property = site;
    final amount = value('asking'), currency = value('currency').toUpperCase();
    if (property == null || !RegExp(r'^[A-Z]{3}$').hasMatch(currency)) {
      error = 'Select an active property and enter a three-letter currency.';
      return;
    }
    if (amount.isNotEmpty &&
        (!RegExp(r'^[1-9][0-9]*$').hasMatch(amount) ||
            (int.tryParse(amount) ?? 0) < 1 ||
            int.parse(amount) > 9007199254740991)) {
      error = 'Enter a positive price in minor units.';
      return;
    }
    for (final field in ['unit_id', 'listing_id']) {
      if (value(field).isNotEmpty && !uuidV7.hasMatch(value(field))) {
        error = 'Check the unit or listing reference.';
        return;
      }
    }
    final data = <String, dynamic>{
      'property_id': property.id,
      'currency': currency,
      if (amount.isNotEmpty) 'asking_price_minor': int.parse(amount),
      for (final name in ['unit_id', 'listing_id'])
        if (value(name).isNotEmpty) name: value(name),
    };
    final key = keyFor(['new', property.version, data]);
    final opened = await account(
      (s) => api.openSale(s, workspace, property, data, key),
    );
    move(_View.detail);
    sale = opened;
    intent = last = null;
    note = 'Sale recorded · ${label(opened.status)}';
  });
  void edit([SaleCheck? before]) => setState(() {
    move(_View.check);
    item = before;
    category = 'LEGAL';
    outcome = before?.status ?? 'OPEN';
    blocking = before?.raw['blocking'] ?? true;
    input('finding').text = before?.raw['finding'] ?? '';
    input('resolution_note').text = before?.raw['resolution_note'] ?? '';
  });
  Future<void> save() => run(() async {
    final current = sale!, prior = item;
    if (prior == null && value('title').isEmpty) {
      error = 'Name this check.';
      return;
    }
    if (prior != null &&
        {'RESOLVED', 'WAIVED'}.contains(outcome) &&
        value('resolution_note').isEmpty) {
      error = 'Explain how you resolved or waived this check.';
      return;
    }
    if (value('professional_appointment_ref').isNotEmpty &&
        !uuidV7.hasMatch(value('professional_appointment_ref'))) {
      error = 'Check the professional appointment reference.';
      return;
    }
    final data = <String, dynamic>{
      'blocking': blocking,
      if (prior == null) ...{
        'category': category,
        'title': value('title'),
      } else
        'status': outcome,
      for (final k in [
        'finding',
        'resolution_note',
        'professional_appointment_ref',
      ])
        if (value(k).isNotEmpty) k: value(k),
    };
    final key = keyFor([
      'check',
      current.id,
      current.version,
      prior?.id,
      prior?.version,
      data,
    ]);
    final result = await account(
      (s) => api.saveSaleCheck(s, workspace, current, prior, data, key),
    );
    move(_View.detail);
    intent = last = null;
    note = 'Due diligence saved · ${label(result.status)}';
    sale = await account((s) => api.readSale(s, workspace, current));
  });
  Future<void> decide() => run(() async {
    final current = sale!, reason = value('reason');
    if (!confirmed ||
        decision == null ||
        !RegExp(r'^[A-Z][A-Z0-9_]{1,63}$').hasMatch(reason)) {
      error =
          'Select an action, enter an uppercase reason code and confirm the review.';
      return;
    }
    final key = keyFor([
      'status',
      current.id,
      current.version,
      decision,
      reason,
    ]);
    final updated = await account(
      (s) => api.endSale(s, workspace, current, decision!, reason, key),
    );
    move(_View.detail);
    sale = updated;
    intent = last = null;
    note = 'Sale recorded · ${label(updated.status)}';
  });
  Widget title(String text) =>
      Text(text, style: Theme.of(context).textTheme.titleLarge);
  Widget button(String text, VoidCallback action, {bool primary = false}) =>
      primary
      ? FilledButton(onPressed: busy ? null : action, child: Text(text))
      : OutlinedButton(onPressed: busy ? null : action, child: Text(text));
  Widget field(String name, String title, {int? max, bool numeric = false}) =>
      TextField(
        controller: input(name),
        key: ValueKey(name),
        enabled: !busy,
        maxLength: max,
        keyboardType: numeric ? TextInputType.number : TextInputType.text,
        decoration: InputDecoration(labelText: title),
      );
  Widget menu(
    String title,
    List<String> items,
    String? selected,
    ValueChanged<String> change,
  ) => DropdownButtonFormField<String>(
    key: ValueKey('$title.$selected'),
    decoration: InputDecoration(labelText: title),
    isExpanded: true,
    initialValue: selected,
    items: [
      for (final v in items) DropdownMenuItem(value: v, child: Text(label(v))),
    ],
    onChanged: busy ? null : (s) => setState(() => change(s!)),
  );
  List<Widget> list() => [
    button('Open a sale', newSale, primary: true),
    menu('Sale stage', ['ALL STAGES', ...saleStages], filter ?? 'ALL STAGES', (
      v,
    ) {
      register(change: true, stage: v == 'ALL STAGES' ? null : v, path: []);
    }),
    if (!busy && error == null && sales.isEmpty)
      const Text(
        'No sales in this view. A buyer’s offer can open a sale automatically.',
      ),
    for (final s in sales)
      ListTile(
        contentPadding: EdgeInsets.zero,
        title: Text(price(s)),
        subtitle: Text(
          '${label(s.raw["sale_kind"])} · ${label(s.status)}\nProperty ${s.property}\nSale ${s.id}',
        ),
        trailing: const Icon(Icons.chevron_right),
        onTap: busy ? null : () => read(s),
      ),
    if (pages.isNotEmpty)
      button(
        'Previous sales',
        () => register(path: pages.take(pages.length - 1).toList()),
      ),
    if (next != null)
      button('Next sales', () => register(path: [...pages, next!])),
    button('Refresh sales', register),
  ];
  List<Widget> createView() => [
    title('Open a sale'),
    const Text(
      'Choose an active property with verified authority. Check the register first to avoid opening a duplicate sale.',
    ),
    DropdownButtonFormField<OwnerRecord>(
      key: ValueKey(sites.length),
      isExpanded: true,
      initialValue: site,
      decoration: const InputDecoration(labelText: 'Property for sale'),
      items: [
        for (final p in places)
          DropdownMenuItem(
            value: p,
            child: Text(
              '${p.title} · ${p.id.substring(28)}',
              overflow: TextOverflow.ellipsis,
            ),
          ),
      ],
      onChanged: busy ? null : (v) => setState(() => site = v),
    ),
    if (places.isEmpty) const Text('No active properties on this page.'),
    if (sites.isNotEmpty)
      button(
        'Previous properties',
        () => newSale(sites.take(sites.length - 1).toList()),
      ),
    if (more != null)
      button('More properties', () => newSale([...sites, more!])),
    field('currency', 'Sale currency', max: 3),
    field('asking', 'Asking price in minor units', numeric: true),
    const Text(
      'Enter kobo for NGN. Opening a sale leaves ownership unchanged.',
    ),
    field('unit_id', 'Unit reference (optional)'),
    field('listing_id', 'Published sale listing reference (optional)'),
    button('Create sale record', create, primary: true),
  ];
  List<Widget> detail(PersonalSale s) => [
    title(price(s)),
    Text('${label(s.raw["sale_kind"])} · ${label(s.status)}'),
    SelectableText('Sale · ${s.id}\nProperty · ${s.property}'),
    for (final k in [
      'unit_id',
      'listing_id',
      'target_closing_date',
      'end_reason',
      'completed_at',
    ])
      if (s.raw[k] != null) Text('${label(k.toUpperCase())} · ${s.raw[k]}'),
    if (s.status == 'COMPLETED')
      const Text('Ownership transfer requires a separate case.'),
    button('Refresh sale', () => read(s)),
    title('Due diligence'),
    if (s.checks.isEmpty)
      const Text(
        'No checks recorded. Review legal, survey and title findings before contracting.',
      ),
    for (final c in s.checks)
      ListTile(
        contentPadding: EdgeInsets.zero,
        title: Text(c.title),
        subtitle: Text(
          [
            label(c.raw['category']),
            label(c.status),
            if (c.blocks) 'Blocks contracting',
            c.raw['finding'],
            c.raw['resolution_note'],
            'Evidence files · ${c.raw["evidence_media_ids"].length}',
          ].whereType<String>().join(' · '),
        ),
        trailing: s.live
            ? IconButton(
                tooltip: 'Update check',
                icon: const Icon(Icons.edit_outlined),
                onPressed: busy ? null : () => edit(c),
              )
            : null,
      ),
    if (s.live) button('Add a check', edit, primary: true),
    SaleRoomPanel(
      key: ValueKey('room.${s.id}.${s.version}'),
      api: api,
      session: widget.session,
      workspace: workspace,
      sale: s,
      picking: widget.picking,
      disabled: busy,
    ),
    title('Offers'),
    if (s.offers.isEmpty) const Text('No offers received.'),
    for (final o in s.offers)
      ListTile(
        contentPadding: EdgeInsets.zero,
        title: Text('${money(s, o["amount_minor"])} · ${label(o["status"])}'),
        subtitle: Text(
          '${o["buyer_display_name"]} · ${o["made_by"]} · ${o["financing"]}\n${o["conditions"].join(" · ")}\nExpiry · ${DateTime.parse(o["expires_at"]).toLocal()}',
        ),
      ),
    if (s.milestones.isNotEmpty) title('Closing checklist'),
    for (final m in s.milestones)
      ListTile(
        contentPadding: EdgeInsets.zero,
        title: Text(m['title']),
        subtitle: Text(
          [
            label(m['status']),
            m['required_for_completion'] ? 'Required' : 'Optional',
            if (m['amount_minor'] != null) money(s, m['amount_minor']),
            if (m['settlement'] == 'PLATFORM')
              'Payment Service · ${money(s, m["paid_minor"])}',
            if (m['due_date'] != null) 'Due ${m["due_date"]}',
          ].join(' · '),
        ),
      ),
    if (s.live)
      button('Manage sale status', () => setState(() => move(_View.end))),
  ];
  List<Widget> checkView() => [
    title(item?.title ?? 'New due diligence check'),
    if (item == null) ...[
      menu(
        'Check category',
        saleCheckCategories,
        category,
        (v) => category = v,
      ),
      field('title', 'Check title', max: 200),
      field('professional_appointment_ref', 'Appointment reference (optional)'),
    ] else
      menu('Check outcome', saleOutcomes, outcome, (v) => outcome = v),
    field('finding', 'Finding', max: 4000),
    CheckboxListTile(
      value: blocking,
      title: const Text('Block contracting until resolved or waived'),
      onChanged: busy ? null : (v) => setState(() => blocking = v!),
    ),
    if (item != null) field('resolution_note', 'Resolution note', max: 2000),
    button('Save check', save, primary: true),
    button('Cancel changes', () => setState(() => move(_View.detail))),
  ];
  List<Widget> endView() => [
    title('Change sale status'),
    Text('Property · ${sale!.property}'),
    Text(price(sale!)),
    const Text(
      'Cancellation or failure closes the data room and withdraws pending offers. Review outstanding obligations separately.',
    ),
    menu(
      'Sale action',
      [sale!.status == 'DISPUTED' ? 'RESUME' : 'DISPUTE', 'CANCEL', 'FAIL'],
      decision,
      (v) {
        decision = v;
        confirmed = false;
      },
    ),
    field('reason', 'Reason code · BUYER_WITHDREW', max: 64),
    CheckboxListTile(
      value: confirmed,
      title: const Text(
        'I reviewed the sale and the consequences of this change',
      ),
      onChanged: busy ? null : (v) => setState(() => confirmed = v!),
    ),
    button('Confirm sale status', decide, primary: true),
    button('Cancel changes', () => setState(() => move(_View.detail))),
  ];
  @override
  Widget build(BuildContext context) {
    if (!active) {
      return const SizedBox.shrink();
    }
    final rows = <Widget>[
      Text('Sales', style: Theme.of(context).textTheme.headlineMedium),
      if (view != _View.register) button('Sales register', register),
      if (busy) const LinearProgressIndicator(),
      if (note != null) Semantics(liveRegion: true, child: Text(note!)),
      if (error != null)
        Semantics(
          liveRegion: true,
          child: Text(
            error!,
            style: TextStyle(color: Theme.of(context).colorScheme.error),
          ),
        ),
      ...switch (view) {
        _View.register => list(),
        _View.open => createView(),
        _View.detail => detail(sale!),
        _View.check => checkView(),
        _View.end => endView(),
      },
    ];
    final content = ListView.separated(
      controller: scroll,
      physics: const AlwaysScrollableScrollPhysics(),
      padding: const EdgeInsets.all(20),
      itemCount: rows.length,
      itemBuilder: (_, i) => rows[i],
      separatorBuilder: (_, _) => const SizedBox(height: 14),
    );
    return view == _View.register
        ? RefreshIndicator(onRefresh: register, child: content)
        : content;
  }
}
