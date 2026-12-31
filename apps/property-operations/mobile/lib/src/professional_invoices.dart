part of 'professional_services.dart';

class _Invoices extends StatefulWidget {
  const _Invoices(this.area, this.m, this.back);
  final ProfessionalServices area;
  final ClientMandate m;
  final VoidCallback back;
  @override
  State<_Invoices> createState() => _InvoicesState();
}

class _InvoicesState extends State<_Invoices> {
  final reason = TextEditingController();
  final pages = <String>[];
  bool busy = false, consent = false;
  String? error, notice, last, intent, invoiceId, chargeId;
  BillingChoice? choice;
  String? approvalId;
  Map<String, dynamic>? external;
  OwnerPage<IssuedInvoice>? page;
  IssuedInvoice? bill;
  InvoiceCharge? charge;
  ClientMandate get m => widget.m;
  Workspace get ws => widget.area.workspace;
  Gateway get api => widget.area.api;
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) {
        load();
      }
    });
  }

  @override
  void dispose() {
    reason.dispose();
    super.dispose();
  }

  Future<T?> send<T>(
    Future<T> Function(Session) request, {
    bool write = false,
  }) async {
    final session = widget.area.session;
    await session.waitUntilIdle();
    if (!mounted) {
      return null;
    }
    return session.scopedRequest(ws, request, write: write);
  }

  Future<void> load({String? message}) async {
    if (busy) {
      return;
    }
    setState(() {
      busy = true;
      page = null;
      charge = null;
      bill = null;
      error = null;
      notice = message;
    });
    final id = invoiceId, cid = chargeId;
    if (id == null) {
      page = await send((s) => api.invoices(s, ws, m, pages.lastOrNull));
    } else {
      bill = await send((s) => api.invoice(s, ws, m, id));
      if (cid != null && bill != null && mounted) {
        charge = await send((s) => api.invoiceCharge(s, ws, bill!, cid));
      }
    }
    if (!mounted) {
      return;
    }
    setState(() {
      busy = false;
      if (page == null && bill == null || cid != null && charge == null) {
        error = 'Could not read the latest invoice records.';
      }
    });
  }

  void select([BillingChoice? a, Map<String, dynamic>? record, String? grant]) {
    reason.clear();
    setState(() {
      choice = a;
      consent = false;
      notice = null;
      error = null;
      external = record;
      approvalId = grant;
    });
  }

  void back() {
    select();
    if (chargeId != null) {
      chargeId = null;
    } else if (invoiceId != null) {
      invoiceId = null;
    } else {
      widget.back();
      return;
    }
    load();
  }

  Future<void> submit() async {
    final a = choice, c = charge, i = bill;
    if (a == null || busy || !consent || c == null || i == null) {
      return;
    }
    final text = reason.text.trim();
    if (text.length < a.min) {
      setState(
        () => error = a.min > 1
            ? 'Give a reason with at least five characters.'
            : 'Enter a reason.',
      );
      return;
    }
    final key = jsonEncode([
      m.id,
      i.id,
      a.name,
      c.id,
      c.version,
      c.digest,
      external?['id'],
      external?['version'],
      approvalId,
      text,
    ]);
    if (key != last) {
      last = key;
      intent = api.newRequestReference();
    }
    setState(() {
      busy = true;
      error = null;
    });
    final state = await send(
      (s) => api.updateInvoiceCharge(
        s,
        ws,
        m,
        i,
        c,
        a,
        intent!,
        text,
        external: external,
        approvalId: approvalId,
      ),
      write: true,
    );
    if (!mounted) {
      return;
    }
    setState(() => busy = false);
    if (state == null) {
      setState(
        () => error =
            'No confirmation received. Check current records before retrying.',
      );
      return;
    }
    select();
    last = null;
    intent = null;
    await load(
      message: switch (a) {
        BillingChoice.approve => 'Charge approved. No payment initiated.',
        BillingChoice.decline => 'Charge declined.',
        BillingChoice.dispute => 'Dispute opened.',
        BillingChoice.withdraw => 'Dispute withdrawn.',
        BillingChoice.sync => 'Collection status · ${displayWords(state)}',
        _ => 'External record · ${displayWords(state)}',
      },
    );
  }

  String cash(int n) => formatAmount(bill!.currency, n);
  String day(String value) => ClientMandate.date(value);
  Widget heading(String label) => Padding(
    padding: const EdgeInsets.only(top: 18, bottom: 8),
    child: Text(label, style: Theme.of(context).textTheme.titleMedium),
  );
  Widget amount(String label, int n) => Padding(
    padding: const EdgeInsets.symmetric(vertical: 6),
    child: Wrap(
      alignment: WrapAlignment.spaceBetween,
      spacing: 10,
      children: [
        Text(label),
        Text(cash(n), style: Theme.of(context).textTheme.titleSmall),
      ],
    ),
  );

  List<Widget> invoiceView(IssuedInvoice i) => [
    if (i.raw['notes']?.isNotEmpty == true) Text(i.raw['notes']),
    if (i.raw['reason']?.isNotEmpty == true) Text(i.raw['reason']),
    for (final line in i.lines) ...[
      heading(line['description']),
      amount(displayWords(line['component']), line['amount_minor']),
      amount('Included tax · ${line["tax_code"]}', line['tax_minor']),
    ],
    const Divider(),
    for (final key in [
      'fee_minor',
      'expense_minor',
      'tax_minor',
      'total_minor',
      'credited_minor',
    ])
      amount(
        key == 'tax_minor'
            ? 'Included tax'
            : key == 'total_minor'
            ? 'Original total'
            : displayWords(key.split('_').first),
        i.raw[key],
      ),
    heading('Instalment schedule'),
    for (final v in i.schedule)
      amount('${v["label"]} · ${v["due_on"]}', v['amount_minor']),
    heading('Charges'),
    for (final c in i.charges)
      ListTile(
        contentPadding: EdgeInsets.zero,
        title: Text('${c.raw["label"]} · ${cash(c.amount)}'),
        subtitle: Text(
          '${displayWords(c.state)}${c.disputed ? " · Disputed" : ""}',
        ),
        trailing: const Icon(Icons.chevron_right),
        onTap: () {
          chargeId = c.id;
          load();
        },
      ),
    for (final v in i.credits)
      Text(
        'Credit ${v["number"]} · ${cash(v["amount_minor"])} · ${v["reason"]}${v["refund_needed"] ? " · Refund required" : ""}',
      ),
    for (final v in i.refunds)
      Text(
        'Refund · ${cash(v["amount_minor"])} · ${displayWords(v["state"])} · ${day(v["checked_at"])}',
      ),
  ];

  List<Widget> previous(Map<String, dynamic> x) => [
    heading('External payment · ${displayWords(x["state"])}'),
    Text(
      '${displayWords(x["method"])} · ${cash(x["amount_minor"])} · ${day(x["paid_on"])}',
    ),
    SelectableText('Reference · ${x["reference"]}'),
    SelectableText('Receipt · ${x["media_id"]}'),
    SelectableText('SHA-256 · ${x["sha256"]}'),
    if (x['reason']?.isNotEmpty == true) Text(x['reason']),
  ];
  List<Widget> chargeView(IssuedInvoice i, InvoiceCharge c) {
    final v = c.raw;
    return [
      heading('${v["label"]} · ${displayWords(v["component"])}'),
      Text(cash(c.amount), style: Theme.of(context).textTheme.headlineSmall),
      Text('Due ${day(v["due_on"])} · ${displayWords(c.state)}'),
      if (v['reason']?.isNotEmpty == true) Text(v['reason']),
      if (c.disputed)
        Text('Disputed on ${day(v["disputed_at"])} · ${v["dispute"]}'),
      if (v['approved_at'] != null)
        Text('Approved on ${day(v["approved_at"])}'),
      if (v['intent_id'] != null) ...[
        SelectableText('Payment reference · ${v["intent_id"]}'),
        if (v['checked_at'] != null) Text('Checked · ${day(v["checked_at"])}'),
        if (v['line_state']?.isNotEmpty == true)
          Text(displayWords(v['line_state'])),
        for (final key in [
          'net_minor',
          'released_minor',
          'reserved_minor',
          'paid_out_minor',
          'refunded_minor',
        ])
          amount(displayWords(key.replaceFirst('_minor', '')), v[key]),
      ],
      ExpansionTile(
        title: const Text('Charge references'),
        tilePadding: EdgeInsets.zero,
        children: [SelectableText(c.id), SelectableText('Terms · ${c.digest}')],
      ),
      if (choice case final a?) ...[
        heading(a.title),
        if (approvalId != null)
          SelectableText('One-use company approval · $approvalId'),
        if (external case final x?) ...previous(x),
        Text(
          a.external
              ? 'Confirm only a payment already made outside Ownesto. Check the original receipt and reference.'
              : a.contest
              ? a == BillingChoice.dispute
                    ? 'Opening a dispute stops pending payouts. It does not issue a refund.'
                    : 'Withdrawing allows eligible payouts to resume.'
              : a == BillingChoice.sync
              ? 'Check the existing payment with Payment Service. An uncertain result may still be pending.'
              : 'This records your decision. Payment needs a separate authorisation.',
        ),
        if (a != BillingChoice.sync)
          TextField(
            controller: reason,
            enabled: !busy,
            minLines: 2,
            maxLines: 6,
            maxLength: a.max,
            decoration: InputDecoration(
              labelText: a.min == 0 ? 'Reason (optional)' : 'Reason',
            ),
          ),
        CheckboxListTile(
          value: consent,
          onChanged: busy ? null : (v) => setState(() => consent = v ?? false),
          title: Text('I reviewed this charge and can act for ${ws.title}.'),
        ),
        Semantics(container: true, liveRegion: true, child: Text(error ?? '')),
        FilledButton(
          onPressed: busy || !consent ? null : submit,
          child: Text('Confirm ${a.title.toLowerCase()}'),
        ),
        TextButton(
          onPressed: busy ? null : () => select(),
          child: const Text('Cancel'),
        ),
      ] else ...[
        for (final x in i.external.where((x) => x['charge_id'] == c.id)) ...[
          ...previous(x),
          if (x['state'] == 'RECORDED')
            for (final a in BillingChoice.values.where(
              (a) => a.external && c.allows(a),
            ))
              OutlinedButton(
                onPressed: () => select(a, x),
                child: Text(a.label),
              ),
        ],
        if (c.uncertain)
          const Text('Payment outcome pending. Do not start another payment.'),
        if (c.state == 'APPROVED')
          const Text(
            'Approved for collection. Checkout requires separate confirmation of beneficiary, fees and total. Those details are unavailable here.',
          ),
        if (ws.kind == WorkspaceKind.business &&
            c.allows(BillingChoice.approve))
          _CompanyCharge(
            widget.area,
            c,
            (id) => select(BillingChoice.approve, null, id),
          ),
        for (final a in BillingChoice.values.where(
          (a) =>
              !a.external &&
              c.allows(a) &&
              !(ws.kind == WorkspaceKind.business &&
                  a == BillingChoice.approve),
        ))
          OutlinedButton(onPressed: () => select(a), child: Text(a.label)),
        TextButton(onPressed: load, child: const Text('Refresh charge')),
      ],
    ];
  }

  @override
  Widget build(BuildContext context) => ListView(
    key: ValueKey([choice, invoiceId, chargeId, pages.lastOrNull].join('/')),
    padding: const EdgeInsets.all(20),
    children: [
      TextButton(
        onPressed: busy ? null : back,
        child: Text(
          chargeId != null
              ? 'Back to invoice'
              : invoiceId != null
              ? 'All invoices'
              : 'Back to mandate',
        ),
      ),
      Text(
        chargeId != null
            ? 'Charge review'
            : invoiceId != null
            ? 'Invoice'
            : 'Issued invoices',
        style: Theme.of(context).textTheme.headlineSmall,
      ),
      heading(m.title),
      Text('${ws.title} · ${displayWords(m.raw["service"])}'),
      if (m.raw['property_ref'] != null)
        SelectableText(
          '${m.raw["property_label"] ?? ""} ${m.raw["property_ref"]}',
        ),
      SizedBox(height: 8, child: busy ? const LinearProgressIndicator() : null),
      Semantics(container: true, liveRegion: true, child: Text(notice ?? '')),
      if (error != null && choice == null) ...[
        Semantics(container: true, liveRegion: true, child: Text(error!)),
        OutlinedButton(
          onPressed: load,
          child: const Text('Reload billing records'),
        ),
      ],
      if (page case final result?) ...[
        if (result.rows.isEmpty)
          Semantics(
            container: true,
            liveRegion: true,
            child: const Text('No issued invoices on this page.'),
          ),
        for (final i in result.rows)
          ListTile(
            contentPadding: EdgeInsets.zero,
            title: Text('${i.number} · ${formatAmount(i.currency, i.total)}'),
            subtitle: Text(
              '${day(i.raw["issued_at"])} · ${displayWords(i.state)}',
            ),
            trailing: const Icon(Icons.chevron_right),
            onTap: () {
              invoiceId = i.id;
              load();
            },
          ),
        if (pages.isNotEmpty)
          TextButton(
            onPressed: () {
              pages.removeLast();
              load();
            },
            child: const Text('Previous page'),
          ),
        if (result.next != null && !pages.contains(result.next))
          OutlinedButton(
            onPressed: () {
              pages.add(result.next!);
              load();
            },
            child: const Text('Next page'),
          ),
      ],
      if (bill case final i?) ...[
        heading(
          '${i.number} · ${day(i.raw["issued_at"])} · ${displayWords(i.state)}',
        ),
        if (chargeId == null)
          ...invoiceView(i)
        else if (charge case final c?)
          ...chargeView(i, c),
      ],
    ],
  );
}
