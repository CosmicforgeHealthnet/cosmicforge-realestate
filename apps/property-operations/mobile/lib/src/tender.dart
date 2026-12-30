part of 'supply.dart';

class _QuoteDesk {
  SupplyPage? page;
  String? cursor;
  final previous = <String?>[];
  InboxRow? request, bid;
  bool composing = false, publishing = false;
  final rows = <int>[0];
  int last = 0;
  final dates = <int, DateTime>{};
  void reset() {
    request = bid = null;
    composing = publishing = false;
    rows
      ..clear()
      ..add(0);
    last = 0;
    dates.clear();
  }
}

extension _QuoteScreen on _SupplyState {
  Future<void> requests([String? next]) => run(() async {
    clear();
    quotes ??= _QuoteDesk();
    final d = quotes!..reset();
    d.page = null;
    d.cursor = next;
    if (!site.read) throw Problem.denied;
    if (business) d.page = await account((s) => api.quoteList(s, site, next));
  });

  Future<void> loadQuote(String id) => run(() async {
    if (!uuidV7.hasMatch(id)) throw Problem.invalid;
    final q = await account((s) => api.quoteRead(s, site, id));
    clear();
    quotes!
      ..reset()
      ..request = q;
  });

  List<String> optionsFor(String key) => v(
    key,
  ).split(',').map((s) => s.trim()).where((s) => s.isNotEmpty).toList();
  InboxRow composeQuote() {
    final d = quotes!;
    if (deadline == null || d.rows.any((i) => d.dates[i] == null)) {
      throw Problem.invalid;
    }
    return {
      'region': v('delivery'),
      'budget_minor': amount('ceiling'),
      'deadline': deadline!.toUtc().toIso8601String(),
      'invite': optionsFor('invites'),
      if (business) ...{
        'budget_id': ref('plan'),
        'budget_line_no': number('line'),
      },
      if (v('asset').isNotEmpty || v('revision').isNotEmpty)
        'replacement': {
          'asset_id': ref('asset'),
          'version': number('revision'),
        },
      'lines': [
        for (final i in d.rows)
          {
            'type_id': v('type$i'),
            'specification': v('spec$i'),
            'quantity': v('qty$i'),
            'unit': v('unit$i'),
            'allowed_brands': optionsFor('brands$i'),
            'allowed_grades': optionsFor('grades$i'),
            'due_at': d.dates[i]!.toUtc().toIso8601String(),
          },
      ],
    };
  }

  Future<void> saveQuote([QuoteCommand? action]) => run(() async {
    final d = quotes!, q = d.request;
    if (proof || action != null && action != QuoteCommand.sync && !consent) {
      throw Problem.invalid;
    }
    final input = action == null ? composeQuote() : null;
    final approval = business && action == QuoteCommand.approve
        ? ref('approval')
        : null;
    final selected = d.bid?['rfq'] as InboxRow?;
    final sig = jsonEncode([
      'quote',
      site.place.source,
      input,
      action?.name,
      q?['grant']['id'],
      q?['version'],
      approval,
      selected,
    ]);
    if (signature != sig) {
      signature = sig;
      intent = api.newIntent();
    }
    final result = await account(
      (s) => input != null
          ? api.quotePropose(s, site, input, intent!)
          : api.quoteRead(
              s,
              site,
              q!['grant']['id'],
              before: q,
              action: action,
              key: intent,
              approval: approval,
              selected: selected,
            ),
    );
    clear();
    d.reset();
    signature = intent = null;
    if (action == QuoteCommand.select) {
      quotes = null;
      list = SupplyList.orders;
      order = result;
    } else {
      d.request = result;
    }
  });

  List<Widget> quoteForm(_QuoteDesk d) => [
    title('Request material quotes'),
    const Text(
      'Invite up to ten supplier workspaces. Use commas between references. Approval is separate. Keep addresses and personal details out of specifications.',
    ),
    field('delivery', 'Delivery region', max: 32),
    field('ceiling', 'Budget ceiling (NGN)', numeric: true),
    if (business) ...[
      field('plan', 'Budget reference'),
      field('line', 'Budget line', numeric: true),
    ],
    field('invites', 'Supplier workspace references'),
    button(
      deadline == null
          ? 'Close bids within 29 days'
          : 'Bids close ${_when(deadline!.toIso8601String())}',
      () => date(false),
    ),
    ExpansionTile(
      title: const Text('Replacing an existing asset?'),
      children: [
        field('asset', 'Asset reference'),
        field('revision', 'Asset revision', numeric: true),
      ],
    ),
    const Text(
      'Choose delivery after closing and within 30 days of today. Use whole quantities for packaged items. Separate optional brands and grades with commas.',
    ),
    for (final i in d.rows) ...[
      const Divider(),
      title('Material ${d.rows.indexOf(i) + 1}'),
      field('type$i', 'Material type reference'),
      field('spec$i', 'Specification', max: 500),
      field('qty$i', 'Quantity', numeric: true),
      select('unit$i', 'Measure', {for (final unit in quoteUnits) unit: unit}),
      field('brands$i', 'Allowed brands (optional)'),
      field('grades$i', 'Allowed grades (optional)'),
      button(
        d.dates[i] == null
            ? 'Choose delivery date'
            : 'Due ${_when(d.dates[i]!.toIso8601String())}',
        () => date(false, material: i),
      ),
      if (d.rows.length > 1)
        button(
          'Remove material ${d.rows.indexOf(i) + 1}',
          () => update(() {
            d.rows.remove(i);
            d.dates.remove(i);
          }),
        ),
    ],
    if (d.rows.length < 10)
      button('Add another material', () => update(() => d.rows.add(++d.last))),
    FilledButton(
      onPressed: busy || proof ? null : () => saveQuote(),
      child: const Text('Save quote request'),
    ),
  ];

  List<Widget> bidView(_QuoteDesk d, InboxRow b) {
    final cost = quotePrice(b),
        enabled = quoteReady(d.request!, b, DateTime.now().toUtc());
    return [
      const Divider(),
      title(cost == null ? 'Check supplier pricing' : _money(cost.total)),
      Text('${b["quantity"]} ${b["unit"]} · ${b["brand"]} ${b["grade"]}'),
      Text('Supplier ${b["seller_id"]}'),
      Text(
        'Per ${b["unit"]} · ${_money(b["unit_minor"])} + ${_money(b["shipping_per_unit_minor"])} shipping + ${_money(b["tax_per_unit_minor"])} tax',
      ),
      Text(
        '${b["lead_days"]} ${b["lead_days"] == 1 ? "day" : "days"} lead time · Expires ${_when(b["expires_at"])}',
      ),
      Text(b['terms']),
      Text(b['warranty']),
      if (site.create && !enabled)
        const Text(
          'Check dates, quantity and remaining budget. Refresh offers before ordering.',
        ),
      if (site.create && enabled && d.bid == null)
        button(
          'Review this bid',
          () => update(() {
            clear();
            d.bid = b;
          }),
        ),
    ];
  }

  List<Widget> quoteDetails(_QuoteDesk d) {
    final q = d.request!,
        g = q['grant'],
        s = q['supplier'],
        now = DateTime.now().toUtc();
    final offers = (s?['offers'] as List? ?? []).cast<InboxRow>();
    final deciding = d.bid != null || d.publishing;
    return [
      title('${_words(q["state"])} · ${g["region"]}'),
      const Text('Save this reference to return to the request.'),
      SelectableText(g['id']),
      button('Refresh quote request', () => loadQuote(g['id'])),
      title('${_money(g["budget_minor"])} ceiling'),
      if (s != null)
        Text(
          '${_money(s["committed_minor"])} committed · ${_words(s["state"])} · Checked ${_when(q["observed_at"])}',
        ),
      Text('Bids close ${_when(g["deadline"])} · Revision ${q["version"]}'),
      if (business)
        Text('Budget ${g["budget_id"]} · Line ${g["budget_line_no"]}'),
      if (g['replacement'] != null)
        Text(
          'Replacing ${g["replacement"]["asset_id"]} · Revision ${g["replacement"]["version"]}',
        ),
      title('Invited suppliers'),
      for (final i in g['invite']) Text(i),
      for (final l in g['lines']) ...[
        const Divider(),
        title('${l["quantity"]} ${l["unit"]} · ${l["specification"]}'),
        Text('Type ${l["type_id"]} · Due ${_when(l["due_at"])}'),
        if (l['allowed_brands']?.isNotEmpty == true)
          Text('Brands · ${l["allowed_brands"].join(", ")}'),
        if (l['allowed_grades']?.isNotEmpty == true)
          Text('Grades · ${l["allowed_grades"].join(", ")}'),
        if (s != null && !offers.any((b) => b['rfq']['line_id'] == l['id']))
          const Text('No offers recorded for this material.'),
        for (final b in offers)
          if (b['rfq']['line_id'] == l['id'] && (d.bid == null || d.bid == b))
            ...bidView(d, b),
      ],
      if (!deciding &&
          site.canRequestExpense &&
          q['state'] == 'PROPOSED' &&
          now.isBefore(DateTime.parse(g['deadline'])))
        expensePanel(SupplyExpense.request(q)),
      if (!now.isBefore(DateTime.parse(g['deadline'])))
        const Text('Bidding has closed.')
      else if (deciding) ...[
        if (d.publishing && business)
          field('approval', 'Commercial expense approval reference'),
        CheckboxListTile(
          value: consent,
          onChanged: busy ? null : (v) => update(() => consent = v ?? false),
          title: Text(
            d.publishing
                ? 'I authorise publication. Invited suppliers may receive this request automatically once approved.'
                : 'I checked this bid and want to propose a purchase for separate approval.',
          ),
        ),
        FilledButton(
          onPressed:
              busy ||
                  !consent ||
                  proof ||
                  d.bid != null && !quoteReady(q, d.bid!, now)
              ? null
              : () => saveQuote(
                  d.publishing ? QuoteCommand.approve : QuoteCommand.select,
                ),
          child: Text(
            d.publishing ? 'Confirm publication' : 'Propose purchase',
          ),
        ),
      ] else if (q['state'] == 'PROPOSED') ...[
        if (site.approve)
          button(
            'Approve publication',
            () => update(() {
              clear();
              d.publishing = true;
            }),
          ),
      ] else if (site.write && !proof)
        button(
          s == null ? 'Send approved request' : 'Refresh offers',
          () => saveQuote(QuoteCommand.sync),
        ),
    ];
  }

  List<Widget> quoteView(_QuoteDesk d) => [
    title('Requests for quotes'),
    if (d.bid != null || d.publishing)
      button(
        'Cancel decision',
        () => update(() {
          clear();
          d.publishing = false;
          d.bid = null;
        }),
      )
    else if (d.composing || d.request != null)
      button('All requests', () => requests(d.cursor))
    else
      button('Back to supplies', () {
        quotes = null;
        browse(cursor);
      }),
    if (d.composing)
      ...quoteForm(d)
    else if (d.request != null)
      ...quoteDetails(d)
    else ...[
      const Text(
        'Compare suppliers against one budget. Orders and payments each require their own approval.',
      ),
      field('request', 'Quote request reference'),
      button('Open request', () => loadQuote(v('request'))),
      if (site.create)
        button(
          'New quote request',
          () => update(() {
            clear();
            d.composing = true;
          }),
        ),
      if (business) ...[
        button('Refresh requests', () => requests(d.cursor)),
        if (d.page?.items.isEmpty == true)
          const Text('No requests on this page.'),
        for (final row in d.page?.items ?? <InboxRow>[])
          ListTile(
            leading: const Icon(Icons.request_quote_outlined),
            title: Text(row['grant']['lines'][0]['specification']),
            subtitle: Text(
              '${_words(row["state"])} · ${_money(row["grant"]["budget_minor"])} · ${_when(row["grant"]["deadline"])}',
            ),
            onTap: busy ? null : () => loadQuote(row['grant']['id']),
          ),
        if (d.previous.isNotEmpty)
          button('Previous requests', () => requests(d.previous.removeLast())),
        if (d.page?.next != null)
          button('More requests', () {
            d.previous.add(d.cursor);
            requests(d.page!.next);
          }),
      ],
    ],
  ];
}
