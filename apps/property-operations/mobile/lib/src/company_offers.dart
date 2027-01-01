import 'dart:convert';
import 'package:flutter/material.dart';
import 'package:intl/intl.dart';
import 'gateway.dart';
import 'models.dart';
import 'portfolio_home.dart';
import 'security_proof.dart';
import 'session_controller.dart';

class CompanyOffers extends StatefulWidget {
  const CompanyOffers({
    super.key,
    required this.session,
    required this.api,
    required this.workspace,
  });
  final SessionController session;
  final Gateway api;
  final Workspace workspace;
  @override
  State<CompanyOffers> createState() => _OffersState();
}

const _labels = {
  'CREATE': 'Save draft',
  'SUBMIT': 'Submit for review',
  'PUBLISH': 'Publish on Marketplace',
  'RETURN': 'Return for changes',
  'RESUME': 'Resume publication',
  'PAUSE': 'Pause offer',
  'WITHDRAW': 'Withdraw offer',
  'COMPLETE': 'Record completion',
};
const _groups = {
  'PROPERTY': 'Properties',
  'PARCEL': 'Land parcels',
  'DEVELOPMENT': 'Developments',
};

class _OffersState extends State<CompanyOffers> {
  Workspace get w => widget.workspace;
  Gateway get api => widget.api;
  SessionController get session => widget.session;
  final scroll = ScrollController();
  final fields = <String, TextEditingController>{};
  final search = TextEditingController();
  TextEditingController input(String name) =>
      fields.putIfAbsent(name, () => TextEditingController());
  String value(String name) => input(name).text.trim();
  List<String> csv(String name) => value(name)
      .split(RegExp(r'[,\n]'))
      .map((v) => v.trim())
      .where((v) => v.isNotEmpty)
      .toList();
  OfferSite? site;
  CompanyOffer? record;
  InboxAccess? member;
  List<OfferSite>? sites;
  List<CompanyOffer>? rows;
  List<InboxRow> history = [];
  String group = 'PROPERTY', purpose = 'RENT', frequency = 'MONTHLY';
  String? cursor, next, action, status, error, notice, key, previous;
  bool busy = false, confirmed = false, proof = false;
  int offset = 0, start = 0;
  bool get creating => action == 'CREATE';
  bool get sale => ['SALE', 'LAND_SALE', 'OFF_PLAN'].contains(purpose);
  List<String> get frequencies => [
    if (!sale) ...['MONTHLY', 'QUARTERLY', 'BIANNUAL', 'ANNUAL'],
    if (sale || purpose == 'LAND_LEASE') 'ONE_TIME',
  ];
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) loadSites();
    });
  }

  @override
  void dispose() {
    for (final f in fields.values) {
      f.dispose();
    }
    scroll.dispose();
    search.dispose();
    super.dispose();
  }

  T result<T>(T? v) {
    if (!mounted || session.current != w || v == null) {
      throw session.problem ?? Problem.conflict;
    }
    return v;
  }

  void top() {
    if (scroll.hasClients) scroll.jumpTo(0);
  }

  void clear() {
    for (final c in fields.values) {
      c.clear();
    }
    action = null;
    error = notice = null;
    proof = confirmed = false;
  }

  Future<void> run(Future<void> Function() task) async {
    if (busy || !mounted) return;
    setState(() {
      busy = true;
      error = notice = null;
    });
    try {
      await session.waitUntilIdle();
      if (!mounted || session.current != w) return;
      member = InboxAccess(
        w,
        result(await session.canonicalRequest((s) => api.myAuthority(s, w))),
      );
      await task();
    } on Problem catch (e) {
      if (e == Problem.stepUp) proof = true;
      if (e == Problem.denied) {
        clear();
        site = null;
        sites = null;
        rows = null;
        record = null;
        history = [];
      }
      error = e.message;
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  Future<void> loadSites({String? after, int page = 0}) => run(() async {
    clear();
    record = null;
    site = null;
    sites = null;
    rows = null;
    history = [];
    start = page;
    cursor = after;
    next = null;
    if (group == 'PROPERTY') {
      final data = result(
        await session.scopedRequest(
          w,
          (s) => api.offerProperties(s, member!, after),
        ),
      );
      sites = data.items;
      next = data.next;
    } else {
      sites = result(
        await session.canonicalRequest(
          (s) => api.offerNodes(s, w, group, page, search.text.trim()),
        ),
      );
    }
    top();
  });
  Future<void> loadPage(OfferSite place, {int page = 0, String? filter}) =>
      run(() async {
        clear();
        site = place;
        record = null;
        history = [];
        rows = null;
        offset = page;
        status = filter;
        rows = result(
          await session.scopedRequest(
            w,
            (s) => api.offerPage(s, member!, place, page, filter),
          ),
        );
        top();
      });
  Future<void> read(String id) async {
    final data = result(
      await session.scopedRequest(
        w,
        (s) => api.offerView(s, member!, site!, id),
      ),
    );
    record = data.record;
    history = data.history;
    top();
  }

  void choose(String stage) {
    setState(() {
      clear();
      action = stage;
      proof = stage == 'PUBLISH';
      purpose = record?.kind ?? offerTypes[group]!.first;
      frequency = record?.frequency ?? frequencies.first;
      input('currency').text = 'NGN';
      input('country_code').text = 'NG';
      if (stage == 'SUBMIT') {
        for (final k in [
          'description',
          'property_type',
          'city',
          'state_region',
          'country_code',
          'floor_area_sqm',
          'land_area_sqm',
          'completion_on',
          'media',
          'features',
        ]) {
          final v = record!.attributes[k];
          if (v != null) {
            input(k).text = v is List ? v.join(', ') : v.toString();
          }
        }
      }
    });
    top();
  }

  int money(String k) {
    final c = value('currency');
    if (!RegExp(r'^[A-Z]{3}$').hasMatch(c) ||
        !RegExp(r'^\d+(\.\d+)?$').hasMatch(value(k))) {
      throw Problem.invalid;
    }
    final digits = NumberFormat.currency(
      name: c,
      locale: 'en_NG',
    ).decimalDigits!;
    final values = value(k).split('.');
    final fraction = values.length == 1 ? '' : values.last;
    if (fraction.length > digits) throw Problem.invalid;
    final amount = int.tryParse(values.first + fraction.padRight(digits, '0'));
    if (amount == null || amount > 1000000000000000) throw Problem.invalid;
    return amount;
  }

  InboxRow content() {
    final area = group == 'PARCEL' ? 'land_area_sqm' : 'floor_area_sqm';
    final size = double.tryParse(value(area));
    if (value('property_type').length < 2 ||
        value('city').length < 2 ||
        value('state_region').length < 2 ||
        !RegExp(r'^[A-Z]{2}$').hasMatch(value('country_code')) ||
        value(area).isNotEmpty &&
            (size == null || !size.isFinite || size <= 0)) {
      throw Problem.invalid;
    }
    final term = int.tryParse(value('term'));
    if (!sale &&
        value('term').isNotEmpty &&
        (term == null || term < 1 || term > 1200)) {
      throw Problem.invalid;
    }
    return {
      for (final k in [
        'description',
        'property_type',
        'city',
        'state_region',
        'country_code',
      ])
        k: value(k),
      'features': csv('features'),
      'media': csv('media'),
      area: ?size,
      if (group == 'DEVELOPMENT' && value('completion_on').isNotEmpty)
        'completion_on': value('completion_on'),
      if (creating)
        'terms': {
          'frequency': frequency,
          if (!sale && term != null) 'term_months': term,
          for (final k in [
            'deposit_minor',
            'service_charge_minor',
            'agency_fee_minor',
            'legal_fee_minor',
          ])
            if (value(k).isNotEmpty) k: money(k),
          'permitted_use': csv('use'),
          'undisclosed_charges': csv('charges'),
        },
    };
  }

  Future<void> save() => run(() async {
    if (!confirmed || proof || action == null) throw Problem.invalid;
    final attributes = creating || action == 'SUBMIT' ? content() : null;
    final signature = jsonEncode([
      w.id,
      site!.source,
      record?.id,
      record?.version,
      action,
      purpose,
      frequency,
      for (final c in fields.values) c.text,
    ]);
    if (signature != previous) {
      previous = signature;
      key = api.newRequestReference();
    }
    final outcome = result(
      await session.scopedRequest(
        w,
        (s) => api.writeOffer(
          s,
          member!,
          site!,
          intent: key!,
          reason: value('reason'),
          action: action!,
          confirmed: confirmed,
          original: record,
          kind: purpose,
          title: value('title'),
          unit: value('unit').isEmpty ? null : value('unit'),
          currency: value('currency'),
          amount: creating ? money('price') : null,
          attributes: attributes,
          reference: value('reference'),
        ),
        write: true,
      ),
    );
    clear();
    previous = null;
    record = outcome;
    history = [];
    rows = null;
    notice = '${outcome.title} · ${displayWords(outcome.state)}';
    await read(outcome.id);
  });
  Future<void> security(String method, String code, String? challenge) =>
      run(() async {
        if (result(
          await session.canonicalRequest(
            (s) =>
                api.confirmAccountProof(s, method, code, challenge: challenge),
          ),
        )) {
          proof = false;
          confirmed = false;
          notice = 'Security confirmed. Check the offer before continuing.';
        }
      });
  Widget field(String k, String label, {bool numeric = false, int max = 120}) =>
      TextField(
        controller: input(k),
        maxLines: max > 500 ? 4 : 1,
        maxLength: max,
        textCapitalization: ['country_code', 'currency'].contains(k)
            ? TextCapitalization.characters
            : TextCapitalization.none,
        keyboardType: numeric
            ? const TextInputType.numberWithOptions(decimal: true)
            : null,
        onChanged: (_) => setState(() => confirmed = false),
        decoration: InputDecoration(labelText: label),
      );
  Widget drop(
    String label,
    List<String> items,
    String current,
    ValueChanged<String> change,
  ) => DropdownButtonFormField<String>(
    key: ValueKey('$label/$current'),
    initialValue: current,
    isExpanded: true,
    decoration: InputDecoration(labelText: label),
    items: [
      for (final k in items)
        DropdownMenuItem(value: k, child: Text(displayWords(k))),
    ],
    onChanged: (v) {
      if (v != null) {
        setState(() {
          confirmed = false;
          change(v);
        });
      }
    },
  );
  Widget describe(String k, dynamic v) {
    if (v is Map) {
      return Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [for (final e in v.entries) describe(e.key, e.value)],
      );
    }
    if (v is List) {
      return Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [for (final i in v) describe(k, i)],
      );
    }
    return SelectableText(
      '${displayWords(k.replaceFirst(RegExp(r"_minor$"), ""))} · ${v is int && k.endsWith("_minor") ? formatAmount(record!.currency, v) : v}',
    );
  }

  List<Widget> edit() => [
    Text(_labels[action]!, style: Theme.of(context).textTheme.titleLarge),
    if (creating) ...[
      drop('Offer type', offerTypes[group]!, purpose, (v) {
        purpose = v;
        frequency = frequencies.first;
      }),
      field('title', 'Public title', max: 200),
      if (group != 'PARCEL') field('unit', 'Unit reference', max: 36),
      field('price', 'Price in major units', numeric: true, max: 20),
      field('currency', 'Currency', max: 3),
      drop('Frequency', frequencies, frequency, (v) => frequency = v),
      if (!sale) field('term', 'Term in months', numeric: true, max: 4),
      ExpansionTile(
        title: const Text('Additional charges and use'),
        children: [
          for (final k in [
            'deposit_minor',
            'service_charge_minor',
            'agency_fee_minor',
            'legal_fee_minor',
          ])
            field(
              k,
              displayWords(k.replaceAll('_minor', '')),
              numeric: true,
              max: 20,
            ),
          field('charges', 'Other charges, comma separated'),
          field('use', 'Permitted uses, comma separated'),
        ],
      ),
    ],
    if (creating || action == 'SUBMIT') ...[
      field('description', 'Public description', max: 6000),
      field('property_type', 'Property type', max: 60),
      field('city', 'Town or city'),
      field('state_region', 'State or region'),
      field('country_code', 'Country code', max: 2),
      if (group == 'PARCEL')
        field('land_area_sqm', 'Land area (m²)', numeric: true)
      else
        field('floor_area_sqm', 'Floor area (m²)', numeric: true),
      if (group == 'DEVELOPMENT')
        OutlinedButton(
          onPressed: () async {
            final d = await showDatePicker(
              context: context,
              firstDate: DateTime(2000),
              lastDate: DateTime(2150),
            );
            if (d != null && mounted) {
              setState(() {
                input('completion_on').text = d.toIso8601String().substring(
                  0,
                  10,
                );
                confirmed = false;
              });
            }
          },
          child: Text(
            value('completion_on').isEmpty
                ? 'Choose expected completion'
                : 'Completion · ${value("completion_on")}',
          ),
        ),
      field('features', 'Features, comma separated', max: 500),
      field('media', 'Company photo or plan references', max: 1600),
      const Text(
        'Enter file references separated by commas. Review requires a description of 40 characters and at least one approved file. Only share public materials.',
      ),
    ],
    if (action == 'COMPLETE')
      field('reference', 'Signed contract reference', max: 300),
    if (['PUBLISH', 'RESUME'].contains(action))
      const Text(
        'The offer and its media will become public if authority, legal and availability checks pass.',
      ),
    if (action == 'WITHDRAW')
      const Text('Withdrawal ends the offer. You cannot reopen it.'),
    field('reason', 'Audit reason', max: 2000),
    if (proof)
      SecurityProof(session: session, api: api, busy: busy, confirm: security),
    CheckboxListTile(
      value: confirmed,
      onChanged: (v) => setState(() => confirmed = v!),
      title: Text('I confirm this action for ${site!.name}'),
    ),
    FilledButton(
      onPressed: confirmed && !proof ? save : null,
      child: Text(
        creating
            ? _labels[action]!
            : 'Confirm ${_labels[action]!.toLowerCase()}',
      ),
    ),
  ];
  @override
  Widget build(BuildContext context) {
    final r = record;
    final body = <Widget>[
      Text('Company offers', style: Theme.of(context).textTheme.headlineSmall),
      Text([w.title, ?site?.name].join(' · ')),
      if (busy) const LinearProgressIndicator(),
      if (notice != null) Semantics(liveRegion: true, child: Text(notice!)),
      if (site == null) ...[
        Wrap(
          spacing: 8,
          children: [
            for (final entry in _groups.entries)
              ChoiceChip(
                label: Text(entry.value),
                selected: group == entry.key,
                onSelected: (_) {
                  group = entry.key;
                  search.clear();
                  loadSites();
                },
              ),
          ],
        ),
        if (group != 'PROPERTY')
          TextField(
            controller: search,
            onSubmitted: (_) => loadSites(),
            decoration: InputDecoration(
              labelText: 'Name or code',
              suffixIcon: IconButton(
                onPressed: () => loadSites(),
                tooltip: 'Search inventory',
                icon: const Icon(Icons.search),
              ),
            ),
          ),
        if (sites?.isEmpty == true)
          const Text('No accessible places on this page.'),
        for (final n in sites ?? <OfferSite>[])
          ListTile(
            title: Text(n.name),
            subtitle: Text(
              '${displayWords(n.scope)} · ${n.source.substring(28)}',
            ),
            trailing: const Icon(Icons.chevron_right),
            onTap: () => loadPage(n),
          ),
        if (cursor != null)
          TextButton(
            onPressed: () => loadSites(),
            child: const Text('First properties'),
          ),
        if (next != null)
          TextButton(
            onPressed: () => loadSites(after: next),
            child: const Text('More properties'),
          ),
        if (start > 0)
          TextButton(
            onPressed: () => loadSites(page: start - 20),
            child: const Text('Previous inventory'),
          ),
        if (group != 'PROPERTY' && sites != null && start < 100000)
          TextButton(
            onPressed: () => loadSites(page: start + 20),
            child: const Text('Next inventory page'),
          ),
        TextButton(
          onPressed: () => loadSites(),
          child: const Text('Reload places'),
        ),
      ] else ...[
        TextButton(
          onPressed: () {
            if (action != null) {
              setState(clear);
            } else if (r != null) {
              loadPage(site!, page: offset, filter: status);
            } else {
              loadSites(after: cursor, page: start);
            }
          },
          child: Text(
            action != null
                ? 'Cancel changes'
                : r != null
                ? 'All offers'
                : 'Choose another place',
          ),
        ),
        if (r == null && action == null) ...[
          drop(
            'Offer status',
            ['ALL', ...offerMoves.values.map((m) => m.to).toSet()],
            status ?? 'ALL',
            (v) => loadPage(site!, filter: v == 'ALL' ? null : v),
          ),
          if (site!.permits(member!.member!, 'content:write'))
            FilledButton(
              onPressed: () => choose('CREATE'),
              child: const Text('New offer'),
            ),
          if (rows?.isEmpty == true)
            const Text('No matching offers on this page.'),
          for (final row in rows ?? <CompanyOffer>[])
            ListTile(
              title: Text(row.title),
              subtitle: Text(
                '${formatAmount(row.currency, row.amount)} · ${displayWords(row.frequency)}\n${displayWords(row.kind)} · ${displayWords(row.state)}',
              ),
              trailing: const Icon(Icons.chevron_right),
              onTap: () => run(() => read(row.id)),
            ),
          if (offset > 0)
            TextButton(
              onPressed: () =>
                  loadPage(site!, page: offset - 20, filter: status),
              child: const Text('Previous offers'),
            ),
          if (rows?.length == 20)
            TextButton(
              onPressed: () =>
                  loadPage(site!, page: offset + 20, filter: status),
              child: const Text('Next offers'),
            ),
          TextButton(
            onPressed: () => loadPage(site!, page: offset, filter: status),
            child: const Text('Refresh offers'),
          ),
        ],
        if (r != null) ...[
          Text(r.title, style: Theme.of(context).textTheme.titleLarge),
          Text(
            '${formatAmount(r.currency, r.amount)} · ${displayWords(r.frequency)}',
            style: Theme.of(context).textTheme.titleMedium,
          ),
          Text(
            '${displayWords(r.kind)} · ${displayWords(r.state)} · Revision ${r.version}',
          ),
          SelectableText('Offer · ${r.id}'),
          if (r.raw['subject_id'] != null)
            SelectableText('Unit · ${r.raw["subject_id"]}'),
          ExpansionTile(
            key: ValueKey(action),
            initiallyExpanded: ['PUBLISH', 'RESUME'].contains(action),
            title: const Text('Terms, charges and public content'),
            children: [describe('details', r.attributes)],
          ),
          ExpansionTile(
            title: const Text('Action history'),
            children: [
              for (final h in history)
                ListTile(
                  title: Text(displayWords(h['action'])),
                  subtitle: Text(
                    DateTime.parse(h['created_at']).toLocal().toString(),
                  ),
                ),
            ],
          ),
          if (r.separated)
            const Text(
              'An independent colleague must publish this submission.',
            ),
          if (action == null) ...[
            for (final act in r.moves)
              OutlinedButton(
                onPressed: () => choose(act),
                child: Text(_labels[act]!),
              ),
            TextButton(
              onPressed: () => run(() => read(r.id)),
              child: const Text('Refresh offer'),
            ),
          ],
        ],
        if (action != null) ...edit(),
      ],
      if (error != null)
        Semantics(
          liveRegion: true,
          child: Text(
            error!,
            style: TextStyle(color: Theme.of(context).colorScheme.error),
          ),
        ),
    ];
    return AbsorbPointer(
      absorbing: busy,
      child: ListView(
        controller: scroll,
        padding: const EdgeInsets.all(20),
        children: [
          for (final child in body)
            Padding(padding: const EdgeInsets.only(bottom: 12), child: child),
        ],
      ),
    );
  }
}
