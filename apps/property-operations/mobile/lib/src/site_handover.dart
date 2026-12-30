part of 'projects.dart';

extension _Completion on _ProjectsState {
  void clearReceipt() {
    transfer?.cancel();
    transfer = null;
    reference = null;
    receipt = care = defects = null;
    preview = null;
    photoLine = null;
    phase = 'BEFORE';
    number = 1;
    linkMilestone = false;
    history.clear();
    step = null;
  }

  void begin(SiteAction? a) {
    update(() {
      edit();
      step = a;
      linkMilestone = false;
      photoLine = null;
      preview = null;
      phase = 'BEFORE';
      number = 1;
    });
  }

  void handover(String ref) {
    if (!uuidV7.hasMatch(ref)) {
      invalid('Enter a valid authority reference.');
      return;
    }
    clearReceipt();
    edit();
    reference = ref;
    grant = schedule = null;
    approved = null;
    perform(SiteAction.receipt);
  }

  Future<void> perform(SiteAction a, {List<String> trail = const []}) async {
    if (busy || a.write && (step != a || !consent || proof)) {
      return;
    }
    final values = <String, dynamic>{};
    if (a == SiteAction.accept) {
      values['reason'] = v('reason');
      if (business) {
        values['approval_id'] = v('approval');
        if (linkMilestone) {
          final milestone = <String, dynamic>{};
          for (final k in ['development', 'milestone', 'certification']) {
            if (!uuidV7.hasMatch(v(k)) ||
                (int.tryParse(v('${k}_version')) ?? 0) < 1) {
              invalid('Check the $k reference and version.');
              return;
            }
            milestone['${k}_id'] = v(k);
            milestone['${k}_version'] = int.parse(v('${k}_version'));
          }
          values['development_milestone'] = milestone;
        }
      }
    } else if (a == SiteAction.link) {
      values['cleaning_id'] = v('cleaning');
      values['schedule_id'] = v('preventive');
      if (v('cleaning') == v('preventive')) {
        invalid('Use separate cleaning and preventive maintenance records.');
        return;
      }
    } else if (a == SiteAction.report) {
      values['issue'] = v('issue');
    }
    if (a.write) {
      final key = jsonEncode([
        reference,
        a.name,
        receipt?['handover']['digest'],
        values,
      ]);
      if (signature != key) {
        signature = key;
        intent = api.newRequestReference();
      }
    }
    preview = null;
    await run(() async {
      final row = await scoped(
        (s) => api.siteHandover(
          s,
          site,
          reference!,
          a,
          receipt: receipt,
          values: values,
          intent: intent,
          before: trail.isEmpty ? null : trail.last,
        ),
        write: a.write,
      );
      edit();
      step = null;
      photoLine = null;
      if (a == SiteAction.receipt || a == SiteAction.accept) {
        receipt = row;
        if (a.write) {
          message = 'Handover accepted. Project spending authority has closed.';
        }
      } else if (a == SiteAction.link || a == SiteAction.care) {
        care = row;
      } else {
        defects = row;
        history
          ..clear()
          ..addAll(trail);
        if (a.write) {
          message = 'Defect reported. Open the list to see other reports.';
        }
      }
    });
  }

  Future<void> loadPhoto() async {
    preview = null;
    await run(() async {
      final token = CancelToken();
      transfer = token;
      final bytes = await scoped(
        (s) => api.sitePhoto(
          s,
          site,
          reference!,
          receipt!,
          photoLine!,
          phase,
          number - 1,
          token,
        ),
      );
      if (!active || token.isCancelled) {
        return;
      }
      if (bytes.length < 8 ||
          !(bytes[0] == 255 && bytes[1] == 216 && bytes[2] == 255 ||
              bytes[0] == 137 &&
                  String.fromCharCodes(bytes.skip(1).take(3)) == 'PNG')) {
        throw Problem.contract;
      }
      preview = bytes;
    });
    transfer = null;
  }

  List<Widget> receiptForm(SiteAction a) => [
    heading(a.title),
    if (a == SiteAction.accept) ...[
      const Text(
        'Acceptance closes spending authority and ends access to the private site photos. Check each line and the inspector’s finding first. This does not start a payment.',
      ),
      if (business) ...[
        field('approval', 'Commercial expense approval'),
        CheckboxListTile(
          value: linkMilestone,
          onChanged: busy
              ? null
              : (v) => update(() => linkMilestone = v ?? false),
          title: const Text('Attach a certified development milestone'),
        ),
        if (linkMilestone)
          for (final k in ['development', 'milestone', 'certification']) ...[
            field(k, '${toTitle(k)} reference'),
            field('${k}_version', '${toTitle(k)} version', numeric: true),
          ],
      ],
      field('reason', 'Acceptance reason', lines: 3),
    ] else if (a == SiteAction.link) ...[
      const Text(
        'Choose existing work opened for this property after acceptance.',
      ),
      field('cleaning', 'Cleaning reference'),
      field('preventive', 'Preventive schedule reference'),
    ] else
      field('issue', 'Describe the defect', lines: 3),
    CheckboxListTile(
      value: consent,
      onChanged: busy ? null : (v) => update(() => consent = v ?? false),
      title: const Text(
        'I confirm this handover action for the selected property.',
      ),
    ),
    if (proof)
      SecurityProof(session: session, api: api, busy: busy, confirm: confirm),
    FilledButton(
      onPressed: busy || !consent || proof ? null : () => perform(a),
      child: Text(a.title),
    ),
    button('Cancel', () => begin(null)),
  ];
  String toTitle(String v) =>
      v[0].toUpperCase() + v.substring(1).toLowerCase().replaceAll('_', ' ');
  List<Widget> handoverLine(InboxRow l, bool accepted) {
    final hire = l['hire'], w = l['workmanship'];
    return [
      const Divider(),
      heading(_price(l['amount_minor'])),
      SelectableText('Request · ${l["request_id"]}'),
      if (l['received_orders'] != null)
        Text(
          'Received orders · ${l["received_orders"]}\nConsumed ${l["consumed"]} · Waste ${l["waste"]} · Loss ${l["loss"]} · Returned ${l["returned"]}',
        ),
      if (l['invoice_matches'] != null)
        for (final row in l['invoice_matches'])
          ExpansionTile(
            title: Text(
              'Invoice · ${_price(row["amount_minor"])} · Quantity ${row["quantity"]}',
            ),
            children: [
              SelectableText(
                '${row["invoice_id"]}\nOrder · ${row["order_id"]}\nReceipt digest · ${row["receipt_digest"]}',
              ),
            ],
          ),
      if (hire != null)
        Text(
          'Usage · ${hire["usage_minutes"]} minutes\nDeposit refunded · ${_price(hire["refunded_deposit_minor"])}',
        ),
      if (w != null)
        SelectableText(
          'Warranty · ${w["warranty_id"]}\n${_when(w["starts_at"])} – ${_when(w["ends_at"])}\n${w["terms"]}',
        ),
      if (!accepted && step == null && l['booking_id'] != null)
        button('Review private photo', () {
          begin(null);
          update(() => photoLine = l);
        }),
    ];
  }

  List<Widget> photos() => [
    heading('Private site evidence'),
    SelectableText('Request · ${photoLine!["request_id"]}'),
    DropdownButtonFormField<String>(
      initialValue: phase,
      decoration: const InputDecoration(labelText: 'Work phase'),
      items: [
        for (final k in ['BEFORE', 'AFTER'])
          DropdownMenuItem(value: k, child: Text(toTitle(k))),
      ],
      onChanged: busy
          ? null
          : (v) => update(() {
              phase = v!;
              preview = null;
            }),
    ),
    DropdownButtonFormField<int>(
      initialValue: number,
      decoration: const InputDecoration(labelText: 'Photo number'),
      items: [
        for (var i = 1; i <= 8; i++)
          DropdownMenuItem(value: i, child: Text('$i')),
      ],
      onChanged: busy
          ? null
          : (v) => update(() {
              number = v!;
              preview = null;
            }),
    ),
    button('Load photo', loadPhoto),
    if (busy && transfer != null)
      TextButton(
        onPressed: () => transfer?.cancel(),
        child: const Text('Cancel download'),
      ),
    if (preview != null)
      Image.memory(
        preview!,
        cacheWidth: 1200,
        semanticLabel: '${toTitle(phase)} work, photo $number',
        errorBuilder: (_, _, _) =>
            const Text('This photo could not be displayed.'),
      ),
    button('Close photo', () => begin(null)),
  ];
  List<Widget> handoverDetails() {
    final r = receipt,
        h = r?['handover'],
        out = h?['outcome'],
        dev = r?['development_milestone'],
        d = defects,
        c = care;
    final accepted = r?['acceptance_id'] != null;
    return [
      button(
        'Back to projects',
        () => update(() {
          edit();
          clearReceipt();
        }),
      ),
      heading('Project handover'),
      SelectableText('Authority · $reference'),
      if (photoLine != null)
        ...photos()
      else if (r != null) ...[
        heading(
          '${accepted ? "Handover accepted" : "Inspector approved"} · version ${h["version"]}',
        ),
        Text(h['summary']),
        SelectableText(
          'Contractor · ${h["contractor_account_id"]}\nInspector · ${h["inspector_account_id"]}',
        ),
        heading('Independent finding'),
        Text(h['finding']),
        Card(
          child: ListTile(
            title: Text(
              'Agreed supply total · ${_price(out["supply_total_minor"])}',
            ),
            subtitle: const Text(
              'Payments and settlement are tracked separately.',
            ),
          ),
        ),
        ExpansionTile(
          title: const Text('Inspection references'),
          children: [
            SelectableText(
              'Contract · ${out["contract_id"]}\nReport · ${h["id"]}\nSchedule digest · ${out["schedule_digest"]}\nHandover digest · ${h["digest"]}',
            ),
            if (out['design_digest'] != null)
              SelectableText('Design digest · ${out["design_digest"]}'),
          ],
        ),
        for (final l in out['lines']) ...handoverLine(l, accepted),
        if (accepted)
          SelectableText(
            'Accepted ${_when(r["accepted_at"])} · ${r["acceptance_id"]}',
          ),
        if (dev != null)
          SelectableText(
            'Development · ${dev["development_id"]}\nMilestone · ${dev["milestone_id"]}\nCertification · ${dev["certification_id"]}',
          ),
        if (step != null)
          ...receiptForm(step!)
        else if (accepted) ...[
          button('View defects', () => perform(SiteAction.defects)),
          if (site.allowed(SiteAction.report))
            button('New defect', () => begin(SiteAction.report)),
          if (site.allowed(SiteAction.care))
            button('View aftercare', () => perform(SiteAction.care)),
          if (site.allowed(SiteAction.care) &&
              site.allowed(SiteAction.link) &&
              c == null)
            button('Connect aftercare', () => begin(SiteAction.link)),
          if (d != null) ...[
            heading('Defects'),
            if (d['items'].isEmpty) const Text('No reports on this page.'),
            for (final item in d['items'])
              Card(
                child: ListTile(
                  title: Text('${item["state"]} · version ${item["version"]}'),
                  subtitle: SelectableText(
                    '${item["report"]["issue"]}\n${item["report"]["reference"]}\n${item["remedy"] ?? ""}\n${item["finding"] ?? ""}',
                  ),
                ),
              ),
            if (history.isNotEmpty)
              button(
                'Newer defects',
                () => perform(
                  SiteAction.defects,
                  trail: history.sublist(0, history.length - 1),
                ),
              ),
            if (d['items'].length == 100)
              button(
                'Older defects',
                () => perform(
                  SiteAction.defects,
                  trail: [...history, d['items'].last['report']['reference']],
                ),
              ),
          ],
          if (c != null) ...[
            heading('Aftercare'),
            SelectableText(
              'Cleaning · ${c["cleaning_state"]} · ${c["work"]["cleaning_id"]}\nPreventive work · ${c["schedule_state"]} · ${c["work"]["schedule_id"]}',
            ),
            Text(
              'Every ${c["interval_days"]} days · Next due ${c["next_due_on"]}',
            ),
            if (c['latest_occurrence_id'] != null)
              SelectableText(
                'Latest work · ${c["latest_occurrence_id"]} · ${c["latest_occurrence_state"]} · ${c["latest_due_on"]}',
              ),
          ],
        ] else if (site.allowed(SiteAction.accept))
          button('Review acceptance', () => begin(SiteAction.accept)),
      ] else if (!busy)
        button('Refresh handover', () => perform(SiteAction.receipt)),
    ];
  }
}
