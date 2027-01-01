part of 'owner_operations.dart';

class _ManagerFinder extends StatefulWidget {
  const _ManagerFinder(this.parent);
  final _ManagerState parent;
  @override
  State<_ManagerFinder> createState() => _ManagerFinderState();
}

class _ManagerFinderState extends State<_ManagerFinder> {
  _ManagerState get p => widget.parent;
  Gateway get api => p.api;
  Workspace get workspace => p.finderWorkspace;
  bool get active => mounted && p.active;
  bool get busy => p.disabled;
  final scroll = ScrollController();
  final fields = <String, TextEditingController>{};
  TextEditingController input(String name) =>
      fields.putIfAbsent(name, () => TextEditingController());
  String value(String name) => input(name).text.trim();
  String view = 'search', service = 'ALL', category = 'ALL', lookup = 'QUOTE';
  bool public = false,
      emergency = false,
      available = false,
      subset = false,
      confirmed = false,
      loaded = false;
  String? next, problem, key, last, agreement;
  DateTime? start;
  Map<String, String> search = {};
  bool published = false;
  List<String> pages = [];
  List<InboxRow> rows = [];
  List<OwnerRecord> sites = [];
  List<OwnerUnit> units = [];
  final selected = <String>{}, extras = <String>{};
  InboxRow? profile, book, pack, quote, appointment;
  OwnerRecord? site;
  @override
  void initState() {
    super.initState();
    input('months').text = '12';
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (active) load('search');
    });
  }

  @override
  void dispose() {
    for (final c in fields.values) {
      c.dispose();
    }
    scroll.dispose();
    super.dispose();
  }

  void reset(String name) {
    view = name;
    problem = null;
    loaded = confirmed = false;
    rows = [];
    sites = [];
    next = null;
    if (scroll.hasClients) scroll.jumpTo(0);
  }

  void show(String name) {
    p.reset();
    setState(() {
      reset(name);
      loaded = true;
    });
  }

  void find() {
    if (value('max_from_price_minor').isNotEmpty && value('currency').isEmpty) {
      setState(
        () => problem = 'Choose a currency for the maximum starting price.',
      );
      return;
    }
    search = {
      for (final k in [
        'region_code',
        'currency',
        'language',
        'max_from_price_minor',
      ])
        if (value(k).isNotEmpty)
          k: k == 'region_code' || k == 'currency'
              ? value(k).toUpperCase()
              : value(k),
      if (service != 'ALL') 'service_code': service,
      if (category != 'ALL') 'property_category': category,
      if (emergency) 'emergency': 'true',
      if (available) 'capacity_available': 'true',
    };
    published = public;
    load('search');
  }

  Future<void> load(String name, {List<String> path = const []}) async {
    if (!active || busy) return;
    setState(() {
      reset(name);
      pages = path;
    });
    switch (name) {
      case 'search':
        final result = await p.request(
          (s) => api.findManagers(
            s,
            workspace,
            search,
            published: published,
            cursor: path.lastOrNull,
          ),
        );
        if (active && result != null) {
          setState(() {
            rows = result.items;
            next = result.next;
            loaded = true;
          });
        }
      case 'profile':
        final result = await p.request(
          (s) => api.viewManager(
            s,
            workspace,
            profile!['profile_id'],
            published: published,
          ),
        );
        if (active && result != null) {
          setState(() {
            profile = result;
            loaded = true;
          });
        }
      case 'prices':
      case 'capacity':
        final result = await p.request(
          (s) => api.managerCatalogue(
            profile!['profile_id'],
            capacity: name == 'capacity',
          ),
        );
        if (active && result != null) {
          setState(() {
            rows = result;
            loaded = true;
          });
        }
      case 'properties':
        final result = await p.request(
          (s) => api.ownerProperties(s, cursor: path.lastOrNull),
        );
        if (active && result != null) {
          setState(() {
            sites = result.items;
            next = result.cursor;
            loaded = true;
          });
        }
    }
  }

  Future<void> subsetUnits(bool on) async {
    setState(() {
      selected.clear();
      units = [];
      subset = on;
    });
    if (!on) return;
    final result = await p.request((s) => api.units(s, site!.id, false));
    if (active && result != null) {
      setState(
        () => units = result
            .where(
              (u) =>
                  u.status == 'ACTIVE' &&
                  [
                    'UNIT',
                    'ROOM',
                    'SHOP',
                    'OFFICE',
                    'WAREHOUSE',
                  ].contains(u.type),
            )
            .toList(),
      );
    }
  }

  Future<void> chooseDate() async {
    final now = DateTime.now();
    final d = await showDatePicker(
      context: context,
      firstDate: now,
      lastDate: DateTime(now.year + 5),
    );
    if (active && d != null) {
      setState(() => start = d);
    }
  }

  Future<void> send(String op) async {
    if (!active || busy) return;
    final months = int.tryParse(value('months')) ?? 0;
    if (op == 'lock' &&
        (start == null ||
            months < 1 ||
            months > 36 ||
            subset && selected.isEmpty)) {
      setState(
        () => problem =
            'Choose a start date and a term from 1 to 36 months. Select units or use the whole property.',
      );
      return;
    }
    final appt =
        op == 'appointment' || op == 'lookup' && lookup == 'APPOINTMENT';
    final ref = op == 'lookup'
        ? value('reference')
        : appt
        ? (appointment?['id'])
        : (quote?['id']);
    final digest = jsonEncode([
      op,
      site?.id,
      profile?['profile_id'],
      book?['price_book_version_id'],
      start?.toIso8601String(),
      months,
      selected.toList(),
      extras.toList(),
      ref,
      appointment?['id'],
      value('reason'),
    ]);
    if (last != digest) {
      last = digest;
      key = api.newIntent();
    }
    setState(() => problem = null);
    final result = await p.request(
      (s) => switch (op) {
        'lock' => api.lockManagerQuote(
          s,
          workspace,
          key!,
          profile: profile!['profile_id'],
          property: site!.id,
          book: book!,
          units: selected.toList(),
          extras: extras.toList(),
          start: start!,
          months: months,
        ),
        'request' => api.requestManager(s, workspace, quote!, key!),
        'cancel' => api.cancelManager(
          s,
          workspace,
          appointment!,
          value('reason'),
          key!,
        ),
        _ => api.managerReference(s, workspace, ref, appointment: appt),
      },
    );
    if (!active || result == null) return;
    key = last = null;
    if (result.containsKey('quote_id')) {
      if (op == 'request' &&
          p.tour.live &&
          p.tour.route == GuidePath.appointment) {
        p.tour.change(GuideMode.complete);
      }
      appointment = result;
      input('reason').clear();
      show('appointment');
    } else {
      quote = result;
      show('quote');
    }
  }

  Widget text(String label, String name, int length, {bool digits = false}) =>
      TextField(
        controller: input(name),
        enabled: !busy,
        maxLength: length,
        keyboardType: digits ? TextInputType.number : TextInputType.text,
        decoration: InputDecoration(labelText: label),
      );
  Widget button(String label, VoidCallback fn) => p.button(label, fn);
  Widget primary(String label, VoidCallback fn, {bool disabled = false}) =>
      FilledButton(onPressed: busy || disabled ? null : fn, child: Text(label));
  Widget check(String label, bool value, ValueChanged<bool> fn) =>
      CheckboxListTile(
        value: value,
        title: Text(label),
        onChanged: busy ? null : (v) => setState(() => fn(v!)),
      );
  Widget menu(
    String label,
    List<String> items,
    String v,
    ValueChanged<String> fn,
  ) => p.menu(label, items, v, (x) => setState(() => fn(x)));
  Widget title(String text) => p.title(text);
  String date(String v) => p.date(v);
  Widget rate(InboxRow r) {
    String amount(int n) => formatAmount(r['currency'], n);
    final b = r['bundle'], percent = r['percent'];
    return Text(
      [
        '${displayWords(r["model"])} · ${displayWords(r["interval"])}',
        if (r['unit_amount_minor'] != null) amount(r['unit_amount_minor']),
        if (r['max_units_per_property'] != null)
          'Up to ${r["max_units_per_property"]} units',
        if (r['mode'] != null) displayWords(r['mode']),
        for (final t in r['tiers'] ?? [])
          'Units ${t["from"]}–${t["to"] ?? "above"} · ${amount(t["amount_minor"])}',
        if (b != null)
          '${amount(b["amount_minor"])} covers ${b["included_units"]} units. ${b["overflow"] == "REJECT"
              ? "No additional units."
              : b["overflow_unit_minor"] != null
              ? "Extra unit · ${amount(b["overflow_unit_minor"])}"
              : "Additional pricing unavailable"}',
        if (percent != null)
          '${percent["basis_points"] / 100}% of ${displayWords(percent["basis"])}',
        if (percent?['min_minor'] != null)
          'Minimum · ${amount(percent["min_minor"])}',
        if (percent?['cap_minor'] != null)
          'Maximum · ${amount(percent["cap_minor"])}',
      ].join('\n'),
    );
  }

  List<Widget> price(InboxRow b) {
    final v = b['version'], tax = v['tax'];
    return [
      Text(
        '${b["region_code"]} · Version ${v["number"]} · Effective ${date(v["effective_from"])}',
      ),
      if (v['effective_to'] != null) Text('Until ${date(v["effective_to"])}'),
      rate(v['rule']),
      if (tax != null)
        Text(
          '${tax["code"]} · ${tax["basis_points"] / 100}% ${tax["inclusive"] ? "included" : "additional"} · ${tax["policy_ref"]}',
        ),
    ];
  }

  List<Widget> quoteDetails(InboxRow q) {
    String amount(int n) => formatAmount(q['currency'], n);
    return [
      title(
        '${q["estimated"] ? "Estimated fee" : "Quoted fee"} · ${amount(q["total_minor"])} · ${displayWords(q["interval"])}',
      ),
      if (profile?['profile_id'] == q['profile_id'])
        Text(profile!['display_name']),
      ExpansionTile(
        title: const Text('Quote and price references'),
        children: [
          SelectableText(
            'Quote · ${q["id"]}\nManager · ${q["profile_id"]}\nPrice version · ${q["price_book_version_id"]}',
          ),
        ],
      ),
      for (final v in q['scope'])
        ExpansionTile(
          title: Text(
            '${site?.id == v["property_id"] ? site!.title : "Property · ${v["property_id"]}"} · ${v["region_code"]} · ${v["unit_ids"].length} ${v["unit_ids"].length == 1 ? "unit" : "units"}',
          ),
          children: [
            SelectableText(v['property_id']),
            SelectableText(v['unit_ids'].join(' · ')),
          ],
        ),
      Text(
        'From ${q["billing_start"]} for ${q["term_months"]} months · ${displayWords(q["state"])} · Expires ${date(q["expires_at"])}',
      ),
      for (final l in q['lines'])
        ListTile(
          contentPadding: EdgeInsets.zero,
          title: Text(
            '${l["description"]} · ${l["quantity"]} × ${amount(l["unit_amount_minor"])}',
          ),
          subtitle: Text(amount(l['amount_minor'])),
        ),
      Text(
        '${q["formula"]}\nGross · ${amount(q["gross_minor"])}\nTax · ${amount(q["tax_minor"])}\nTotal · ${amount(q["total_minor"])}',
      ),
      if (q['addons']?.isNotEmpty == true)
        Text('Extras · ${q["addons"].join(", ")}'),
    ];
  }

  List<Widget> profileDetails(InboxRow r) => [
    title(r['display_name']),
    Text(r['bio']),
    Text(
      '${r["years_experience"]} years’ experience · ${r["languages"]?.join(", ") ?? ""}\n${r["specialisations"]?.join(" · ") ?? ""}\n${r["region_codes"]?.join(", ") ?? ""}',
    ),
    if (r['emergency_coverage'])
      Text('Emergency coverage · ${r["emergency_hours"]}'),
    for (final b in r['badges'] ?? [])
      Text(
        [
          '${displayWords(b["kind"])} · ${b["source"]}',
          if (b['verified_at'] != null) 'Checked ${date(b["verified_at"])}',
          if (b['expires_at'] != null) 'Expires ${date(b["expires_at"])}',
        ].join('\n'),
      ),
    GuideSpot(
      'pm-prices',
      primary('Packages and prices', () => load('prices')),
    ),
    button('Check capacity', () => load('capacity')),
  ];
  List<Widget> appointmentView(InboxRow a) => [
    title('Appointment · ${displayWords(a["state"])}'),
    SelectableText(
      'Reference · ${a["id"]}\nManager · ${a["profile_id"]}\nQuote · ${a["quote_id"]}\nExpires ${date(a["expires_at"])}',
    ),
    if (a['agreement_id'] != null)
      SelectableText('Agreement · ${a["agreement_id"]}'),
    if (a['agreement_id'] != null)
      button(
        'Review agreement',
        () => setState(() => agreement = a['agreement_id']),
      ),
    if (a['reason'] != null) Text(a['reason']),
    if (a['quote'] != null)
      ExpansionTile(
        title: const Text('Quoted services'),
        children: quoteDetails(a['quote']),
      ),
    button('Refresh appointment', () => send('appointment')),
    if (cancellableManagerRequests.contains(a['state']))
      ExpansionTile(
        title: const Text('Cancel appointment'),
        children: [
          text('Reason for cancellation', 'reason', 500),
          check(
            'Release this capacity and end any pending agreement',
            confirmed,
            (v) => confirmed = v,
          ),
          primary(
            'Confirm cancellation',
            () => send('cancel'),
            disabled: !confirmed || p.proof,
          ),
        ],
      ),
  ];
  @override
  Widget build(BuildContext context) {
    if (!active) return const SizedBox.shrink();
    if (agreement != null) {
      return _ManagementTerms(p, agreement!, () {
        setState(() => agreement = null);
        load('search');
      });
    }
    final children = <Widget>[
      Wrap(
        spacing: 8,
        children: [
          button('Back to assignments', p.leaveFinder),
          if (view != 'search') button('Find a manager', () => load('search')),
          if (view == 'search')
            button(
              'Management agreements',
              () => setState(() => agreement = ''),
            ),
          button('Track quote or appointment', () => show('lookup')),
          if (['prices', 'capacity', 'properties', 'terms'].contains(view))
            button('Manager profile', () => load('profile')),
        ],
      ),
      if (view == 'search') ...[
        title('Find a property manager'),
        ExpansionTile(
          title: const Text('Region, services and pricing'),
          children: [
            text('Region code, e.g. NG-LA', 'region_code', 6),
            menu(
              'Service',
              ['ALL', ...managerServices],
              service,
              (v) => service = v,
            ),
            menu(
              'Property category',
              ['ALL', ...managerCategories],
              category,
              (v) => category = v,
            ),
            text('Language code', 'language', 80),
            text('Currency code', 'currency', 3),
            text(
              'Maximum starting price in minor units',
              'max_from_price_minor',
              15,
              digits: true,
            ),
            check('Available capacity', available, (v) => available = v),
            check('Emergency coverage', emergency, (v) => emergency = v),
            check(
              'Use the public directory for search and profiles',
              public,
              (v) => public = v,
            ),
            primary('Search managers', find),
          ],
        ),
        if (loaded && rows.isEmpty)
          const Text('No published managers match these filters.'),
        for (final r in rows) ...[
          title(r['display_name']),
          Text(
            '${r["years_experience"]} years’ experience · ${r["region_codes"]?.join(", ") ?? ""}',
          ),
          for (final o in r['offers'] ?? [])
            Text(
              '${displayWords(o["service_code"])} · ${o["region_code"]} ${o["from_price_minor"] == null ? "" : " · From ${formatAmount(o["currency"], o["from_price_minor"])}"} · ${displayWords(o["interval"])}',
            ),
          guideFirst(
            r == rows.first,
            'pm-profile',
            button('View ${r["display_name"]}', () {
              profile = r;
              load('profile');
            }),
          ),
          const Divider(),
        ],
      ],
      if (view == 'profile' && loaded) ...profileDetails(profile!),
      if (view == 'capacity' && loaded) ...[
        title('Remaining capacity'),
        const Text('Capacity can change until a reservation is confirmed.'),
        if (rows.isEmpty) const Text('No capacity information available.'),
        for (final c in rows)
          Text(
            '${displayWords(c["service_code"])} · ${displayWords(c["property_category"])} · ${c["region_code"]} · ${c["units_available"]} units',
          ),
        button('Packages and prices', () => load('prices')),
      ],
      if (view == 'prices' && loaded) ...[
        title('Published packages'),
        if (rows.isEmpty) const Text('No current price books.'),
        for (final r in rows) ...[
          title('${r["name"]} · ${displayWords(r["property_category"])}'),
          Text(r['description'] ?? ''),
          if (r['inclusions']?.isNotEmpty == true)
            Text('Includes · ${r["inclusions"].join(", ")}'),
          if (r['exclusions']?.isNotEmpty == true)
            Text('Excludes · ${r["exclusions"].join(", ")}'),
          Text(r['terms'] ?? ''),
          for (final b in r['price_books']) ...[
            ...price(b),
            guideFirst(
              r == rows.first && b == r['price_books'].first,
              'pm-package',
              primary(
                'Choose property for ${r["name"]} · ${b["region_code"]}',
                () {
                  book = b;
                  pack = r;
                  load('properties');
                },
              ),
            ),
          ],
        ],
      ],
      if (view == 'properties' && loaded) ...[
        title('Choose the property to be managed'),
        if (sites.isEmpty) const Text('No properties on this page.'),
        for (final s in sites)
          guideFirst(
            s == sites.first,
            'pm-property',
            ListTile(
              title: Text(s.title),
              subtitle: Text(s.id),
              onTap: busy
                  ? null
                  : () {
                      site = s;
                      selected.clear();
                      extras.clear();
                      subset = false;
                      start = null;
                      show('terms');
                    },
            ),
          ),
      ],
      if (view == 'terms') ...[
        title('${pack!["name"]} · ${site!.title}'),
        SelectableText(site!.id),
        ...price(book!),
        button(
          start == null
              ? 'Choose billing start'
              : 'Billing start · ${start!.toIso8601String().substring(0, 10)}',
          chooseDate,
        ),
        text('Term in months', 'months', 2, digits: true),
        CheckboxListTile(
          value: subset,
          onChanged: busy ? null : (v) => subsetUnits(v!),
          title: const Text('Select specific units'),
        ),
        if (!subset)
          const Text(
            'Quote for the entire property, including all active manageable units.',
          )
        else if (units.isEmpty && !busy)
          const Text(
            'No eligible units loaded. Select the whole property or retry.',
          )
        else
          for (final u in units)
            check(
              '${u.label} · ${u.id.substring(28)}',
              selected.contains(u.id),
              (v) => v ? selected.add(u.id) : selected.remove(u.id),
            ),
        for (final x in book!['version']['addons'] ?? []) ...[
          check(
            x['name'],
            extras.contains(x['key']),
            (v) => v ? extras.add(x['key']) : extras.remove(x['key']),
          ),
          rate(x['rule']),
        ],
        const Text(
          'Locking a quote does not appoint the manager or authorise payment.',
        ),
        GuideSpot(
          'pm-lock',
          primary('Lock quote', () => send('lock'), disabled: p.proof),
        ),
      ],
      if (view == 'lookup') ...[
        menu(
          'Reference type',
          ['QUOTE', 'APPOINTMENT'],
          lookup,
          (v) => lookup = v,
        ),
        text('Reference', 'reference', 36),
        primary('Find request', () => send('lookup')),
      ],
      if (view == 'quote') ...[
        ...quoteDetails(quote!),
        button('Refresh quote', () => send('quote')),
        if (quote!['state'] == 'LOCKED') ...[
          check(
            'I agree to the quoted terms for the property and units shown. This requests an appointment and holds capacity.',
            confirmed,
            (v) => confirmed = v,
          ),
          GuideSpot(
            'pm-request',
            primary(
              'Request appointment',
              () => send('request'),
              disabled: !confirmed || p.proof,
            ),
          ),
        ],
      ],
      if (view == 'appointment') ...appointmentView(appointment!),
      if (loaded && ['search', 'properties'].contains(view)) ...[
        if (pages.isNotEmpty)
          button(
            'Previous page',
            () => load(view, path: pages.sublist(0, pages.length - 1)),
          ),
        if (next != null)
          button('Next page', () => load(view, path: [...pages, next!])),
      ],
      if (busy) const LinearProgressIndicator(),
      if (!loaded && !busy) button('Retry', () => load(view, path: pages)),
      if (p.proof)
        SecurityProof(
          session: p.finderSession,
          api: api,
          busy: busy,
          confirm: p.confirm,
        ),
      if (problem != null || p.error != null || p.note != null)
        Semantics(liveRegion: true, child: Text(problem ?? p.error ?? p.note!)),
    ];
    return ListView.separated(
      controller: scroll,
      padding: const EdgeInsets.all(20),
      itemCount: children.length,
      itemBuilder: (_, i) => children[i],
      separatorBuilder: (_, _) => const SizedBox(height: 12),
    );
  }
}
