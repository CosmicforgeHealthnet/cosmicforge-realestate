part of 'projects.dart';

extension _PaymentDesk on _ProjectsState {
  ProjectBilling get billing => ProjectBilling(site, grant!);
  void clearBilling() {
    edit();
    paying = false;
    payables = null;
    payable = previewCharge = payment = proposalData = checkout = refund = null;
    paymentStep = null;
    custody = false;
    phaseName = 'INSTALLMENT';
    mode = 'IN_APP';
    chargeReference = uncertain = '';
  }

  void choosePayment([PaymentStep? step]) {
    update(() {
      edit();
      paymentStep = step;
      checkout = refund = null;
    });
  }

  int minor(String key) {
    final raw = v(key);
    if (!RegExp(r'^[0-9]{1,14}([.][0-9]{1,2})?$').hasMatch(raw)) {
      return -1;
    }
    final parts = raw.split('.');
    return int.parse(parts.first) * 100 +
        (parts.length == 1 ? 0 : int.parse(parts.last.padRight(2, '0')));
  }

  Future<void> prepareCharge() async {
    if (proof || busy) {
      return;
    }
    final p = payable!;
    final total = minor('amount'),
        tax = phaseName == 'DEPOSIT' ? 0 : minor('tax'),
        fee = phaseName == 'DEPOSIT' || mode == 'EXTERNAL' ? 0 : minor('fee');
    if (tax < 0 || fee < 0 || total <= tax + fee || total > p['amount_minor']) {
      invalid(
        'Keep the total within the payable and above included tax and fees. Enter amounts to two decimal places.',
      );
      return;
    }
    final now = DateTime.now();
    if (expiry == null ||
        !expiry!.isAfter(now) ||
        expiry!.isAfter(now.add(const Duration(hours: 24))) ||
        expiry!.isAfter(DateTime.parse(grant!['expires_at']))) {
      invalid(
        'Choose a future expiry within 24 hours and before the authority ends.',
      );
      return;
    }
    if (!uuidV7.hasMatch(v('wallet')) ||
        !uuidV7.hasMatch(v('policy')) ||
        v('version').isEmpty ||
        utf8.encode(v('version')).length > 100) {
      invalid('Enter the approved wallet, policy reference and version.');
      return;
    }
    proposalData = {
      'reference_id': p['reference_id'],
      'charge_id': chargeReference,
      'payer_wallet_id': v('wallet'),
      'policy_id': v('policy'),
      'policy_version': v('version'),
      'amount_minor': total,
      'tax_minor': tax,
      'fee_minor': fee,
      'phase': phaseName,
      'mode': mode,
      'requires_custody': custody,
      'expires_at': expiry!.toUtc().toIso8601String(),
    };
    await processPayment(PaymentStep.preview);
  }

  Future<void> processPayment(PaymentStep a) async {
    if (busy ||
        proof ||
        a.write &&
            a != PaymentStep.preview &&
            (a != paymentStep || !consent || uncertain.isNotEmpty)) {
      return;
    }
    final prior = payment ?? previewCharge;
    final charge = prior?['charge']?['charge_id'] as String? ?? v('charge');
    if ((a == PaymentStep.status || a == PaymentStep.refund) &&
        !uuidV7.hasMatch(charge)) {
      invalid('Check the charge reference.');
      return;
    }
    if (a.write) {
      final key = jsonEncode([
        a.name,
        charge,
        proposalData,
        prior?['approval_digest'],
        prior?['charge']?['digest'],
        v('approval'),
        v('provider'),
        v('external'),
      ]);
      if (signature != key) {
        signature = key;
        intent = api.newRequestReference();
      }
    }
    checkout = refund = null;
    await run(() async {
      late InboxRow row;
      try {
        row = await scoped(
          (s) => api.projectBilling(
            s,
            billing,
            a,
            prior: prior,
            chargeId: charge,
            intent: intent,
            proposal: proposalData,
            approval: business ? v('approval') : null,
            refund: v('refund'),
            provider: v('provider'),
            external: v('external'),
          ),
          write: a.write,
        );
      } catch (e) {
        if (a.write &&
            a != PaymentStep.preview &&
            [
              Problem.network,
              Problem.unavailable,
              Problem.contract,
            ].contains(e)) {
          uncertain = charge;
          paymentStep = null;
          consent = false;
        }
        rethrow;
      }
      if (a == PaymentStep.preview) {
        final item = row['charge']['payable'];
        if ([
          'payee_account_id',
          'payee_workspace_id',
          'amount_minor',
          'evidence_digest',
        ].any((k) => item[k] != payable![k])) {
          throw Problem.conflict;
        }
        previewCharge = row;
        payable = null;
      } else if (a == PaymentStep.payables) {
        payables = (row['items'] as List).cast<InboxRow>();
      } else if (a == PaymentStep.refund) {
        refund = row;
        payment = {...payment!, 'payment': row['receipt']};
      } else if (a == PaymentStep.checkout) {
        checkout = row;
      } else {
        previewCharge = proposalData = null;
        payment = row;
        uncertain = '';
      }
      edit();
      paymentStep = null;
      if (a == PaymentStep.checkout) {
        message =
            'Checkout requested. Refresh this charge to confirm collection.';
      }
      if (a == PaymentStep.external) {
        message =
            'External reference submitted. Check the provider receipt for confirmation.';
      }
    });
  }

  Future<void> launchCheckout(Uri target) async {
    if (!active || busy) {
      return;
    }
    try {
      if (await launchUrl(target, mode: LaunchMode.externalApplication)) {
        return;
      }
    } catch (_) {
      /* Keep the charge reference visible for a status check. */
    }
    if (active) {
      invalid('Unable to open checkout. Check the charge before continuing.');
    }
  }

  List<Widget> paymentForm(InboxRow p) => [
    heading('Prepare charge'),
    SelectableText(
      '${p["category_key"]} · ${p["reference_id"]}\nUp to ${_price(p["amount_minor"])}',
    ),
    const Text(
      'Use the approved wallet and current payment policy. The total includes tax. The fee comes from the beneficiary’s share.',
    ),
    field('wallet', 'Payer wallet'),
    field('policy', 'Payment policy'),
    field('version', 'Policy version'),
    DropdownButtonFormField<String>(
      initialValue: mode,
      decoration: const InputDecoration(labelText: 'Method'),
      isExpanded: true,
      items: const [
        DropdownMenuItem(value: 'IN_APP', child: Text('CosmicForge Pay')),
        DropdownMenuItem(
          value: 'EXTERNAL',
          child: Text('Verified external payment'),
        ),
      ],
      onChanged: busy
          ? null
          : (s) => update(() {
              mode = s!;
              if (phaseName == 'DEPOSIT') {
                phaseName = 'INSTALLMENT';
              }
            }),
    ),
    DropdownButtonFormField<String>(
      key: ValueKey(mode),
      initialValue: phaseName,
      decoration: const InputDecoration(labelText: 'Phase'),
      items: [
        if (mode == 'IN_APP')
          const DropdownMenuItem(value: 'DEPOSIT', child: Text('Deposit')),
        const DropdownMenuItem(value: 'INSTALLMENT', child: Text('Instalment')),
        if (p['receipt_digest'] != null) ...[
          const DropdownMenuItem(value: 'MILESTONE', child: Text('Milestone')),
          const DropdownMenuItem(
            value: 'FINAL',
            child: Text('Final after handover'),
          ),
        ],
      ],
      onChanged: busy ? null : (s) => update(() => phaseName = s!),
    ),
    field('amount', 'Total payable (NGN)', numeric: true),
    if (phaseName != 'DEPOSIT')
      field('tax', 'Included tax (NGN)', numeric: true),
    if (phaseName != 'DEPOSIT' && mode == 'IN_APP')
      field('fee', 'Deducted fee (NGN)', numeric: true),
    button(
      expiry == null
          ? 'Charge expiry within 24 hours'
          : 'Expires ${_when(expiry!.toIso8601String())}',
      date,
    ),
    CheckboxListTile(
      value: custody,
      title: const Text('Custody required by the agreed terms'),
      onChanged: busy ? null : (b) => update(() => custody = b ?? false),
    ),
    FilledButton(
      onPressed: busy || proof ? null : prepareCharge,
      child: const Text('Preview charge'),
    ),
    button(
      'Cancel',
      () => update(() {
        clearBilling();
        paying = true;
      }),
    ),
  ];
  List<Widget> receiptSummary(InboxRow r) => [
    heading('Payment receipt'),
    Text(
      'Collection · ${r["collection_state"] == "" ? "Awaiting confirmation" : r["collection_state"]}\nSettlement · ${r["settlement_state"] == "" ? "Awaiting confirmation" : r["settlement_state"]}',
    ),
    Text(r['funding_confirmed'] ? 'Funding confirmed' : 'Funding unconfirmed'),
    if (r['remedy_review_required'])
      const Text('This payment requires review before further action.'),
    Text(
      'Refunded · ${_price(r["refunded_minor"])}\nRefund pending · ${_price(r["refund_pending_minor"])}\nReversed · ${_price(r["reversed_minor"])}',
    ),
    if (r['allocation'] != null) ...[
      Text('Allocation · version ${r["allocation"]["version"]}'),
      for (final line in r['allocation']['lines'])
        Text(
          '${line["kind"]} · ${_price(line["amount_minor"])}\nReleased · ${_price(line["released_minor"])}',
        ),
    ],
  ];
  List<Widget> chargeSummary(InboxRow c) {
    final r = payment?['payment'],
        p = c['payable'],
        review = previewCharge,
        a = paymentStep,
        check = checkout,
        ret = refund;
    final isCurrent = DateTime.parse(c['expires_at']).isAfter(DateTime.now());
    final actions = uncertain.isNotEmpty || checkout != null
        ? <PaymentStep>{}
        : review != null
        ? {if (isCurrent && billing.canPay(c)) PaymentStep.authorize}
        : billing.choices(payment!);
    final url = check?['checkout_url'] == null
        ? null
        : Uri.parse(check!['checkout_url']);
    return [
      heading(
        review != null
            ? 'Review charge'
            : r != null
            ? 'Payment status'
            : 'Authorised · collection unconfirmed',
      ),
      SelectableText(
        '${p["kind"]} · ${p["category_key"]} · ${p["reference_id"]}\n${c["phase"]} · ${c["mode"] == "IN_APP" ? "CosmicForge Pay" : "External"} · ${c["requires_custody"] ? "Custody required" : "No custody requested"}',
      ),
      heading('Total payable · ${_price(c["amount_minor"])}'),
      Text(
        'Included tax · ${_price(c["tax_minor"])}\nDeducted fee · ${_price(c["fee_minor"])}\n${c["phase"] == "DEPOSIT" ? "Refundable deposit" : "Net beneficiary amount"} · ${_price(c["amount_minor"] - c["tax_minor"] - c["fee_minor"])}',
      ),
      SelectableText(
        'Charge reference · ${c["charge_id"]}\nExpires ${_when(c["expires_at"])}',
      ),
      SelectableText(
        'Payer · ${c["approved_payer_account_id"]}\nWallet · ${c["payer_wallet_id"]}',
      ),
      SelectableText(
        'Beneficiary · ${p["payee_account_id"]}\nSupplier workspace · ${p["payee_workspace_id"]}',
      ),
      SelectableText('Policy · ${c["policy_id"]} · ${c["policy_version"]}'),
      if (review != null) ...[
        Text(
          'Authorisation requires fresh security confirmation${business ? " and a separate company approval" : ""}.',
        ),
        SelectableText('Approval digest · ${review["approval_digest"]}'),
        if (review['operation'] != null)
          SelectableText(
            '${review["approval_action"]} · Budget ${review["operation"]["budget_id"]} · Line ${review["operation"]["budget_line_no"]}',
          ),
      ],
      if (r != null) ...receiptSummary(r),
      if (uncertain.isNotEmpty)
        SelectableText(
          'Outcome unconfirmed. Keep reference $uncertain and refresh this charge before taking another action.',
        ),
      if (check != null)
        SelectableText('Checkout · ${check["state"]} · ${check["intent_id"]}'),
      if (url != null && isCurrent)
        button('Continue on ${url.host}', () => launchCheckout(url)),
      if (a == null) ...[
        for (final action in actions)
          button(action.title, () => choosePayment(action)),
        if (payment != null || uncertain.isNotEmpty)
          button('Refresh charge', () => processPayment(PaymentStep.status)),
        if (uncertain.isEmpty)
          button(
            'Other charge',
            () => update(() {
              clearBilling();
              paying = true;
            }),
          ),
        if (r != null) ...[
          field('refund', 'Refund reference'),
          button('Check refund', () => processPayment(PaymentStep.refund)),
          if (ret != null)
            SelectableText(
              'Refund · ${ret["state"]} · ${_price(ret["amount_minor"])}\nCase · ${ret["case_id"]}',
            ),
        ],
      ] else ...[
        heading(a.title),
        if (a == PaymentStep.authorize && business)
          field('approval', 'Company payment approval'),
        if (a == PaymentStep.external) ...[
          field('provider', 'Provider account'),
          field('external', 'External payment reference'),
        ],
        CheckboxListTile(
          value: consent,
          onChanged: busy ? null : (v) => update(() => consent = v ?? false),
          title: const Text(
            'I confirm this payment action for the amount and parties above.',
          ),
        ),
        FilledButton(
          onPressed: busy || proof || !actions.contains(a) || !consent
              ? null
              : () => processPayment(a),
          child: Text('Confirm ${a.title.toLowerCase()}'),
        ),
        button('Cancel', () => choosePayment()),
      ],
      if (!isCurrent)
        const Text('Charge expiry reached. Refresh before continuing.'),
    ];
  }

  List<Widget> billingView() {
    final c = (payment ?? previewCharge)?['charge'];
    return [
      button('Back to project', () => update(clearBilling)),
      heading('Project payments'),
      SelectableText('${grant!["scope"]}\nProject · ${grant!["project_id"]}'),
      if (proof)
        SecurityProof(session: session, api: api, busy: busy, confirm: confirm),
      if (c != null)
        ...chargeSummary(c)
      else if (payable != null)
        ...paymentForm(payable!)
      else ...[
        field('charge', 'Charge reference'),
        button('Find charge', () => processPayment(PaymentStep.status)),
        button(
          'View approved payables',
          () => processPayment(PaymentStep.payables),
        ),
        if (payables != null && payables!.isEmpty)
          const Text('No current payables for this project.'),
        for (final p in payables ?? <InboxRow>[])
          Card(
            child: Padding(
              padding: const EdgeInsets.all(14),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  SelectableText(
                    '${p["kind"]} · ${p["category_key"]}\n${p["reference_id"]}',
                  ),
                  Text('Payable ceiling · ${_price(p["amount_minor"])}'),
                  SelectableText('Beneficiary · ${p["payee_account_id"]}'),
                  if (billing.canPay(null))
                    button(
                      'Prepare charge',
                      () => update(() {
                        edit();
                        payable = p;
                        chargeReference = api.newRequestReference();
                        for (final key in ['fee', 'tax']) {
                          fields
                                  .putIfAbsent(
                                    key,
                                    () => TextEditingController(),
                                  )
                                  .text =
                              '0';
                        }
                      }),
                    ),
                ],
              ),
            ),
          ),
      ],
    ];
  }
}
