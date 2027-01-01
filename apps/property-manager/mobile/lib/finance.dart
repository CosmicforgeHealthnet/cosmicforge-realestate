part of 'main.dart';

String payoutUpdate(P164ResultItemsItem item) {
  const notes = <String, String>{
    'PENDING_APPROVAL':
        'Awaiting independent review. No transfer has been approved.',
    'APPROVED': 'Approved for transfer. Check back for payment confirmation.',
    'INITIATED':
        'Transfer in progress. Refresh for an update without submitting again.',
    'PENDING_READBACK':
        'Transfer unconfirmed. Refresh this request and do not submit again.',
    'PAID': 'Payment confirmed by the payment service.',
    'REVERSED':
        'Payment reversed. Contact support with this reference before taking further action.',
    'FAILED': 'The transfer failed. Contact support with this reference.',
    'REJECTED':
        'Request declined. Review the decision with support before taking further action.',
  };
  final note = item.reason_code == 'PAYMENT_CONTEXT_MISMATCH'
      ? 'Transfer details need review. Contact support with this reference. Do not submit again.'
      : (notes[item.state] ?? notes['PENDING_READBACK']!);
  return '$note Reference ${item.id}';
}

Json statementDates(DateTimeRange selected) {
  DateTime utc(DateTime d) => DateTime.utc(d.year, d.month, d.day);
  return {
    'from': utc(selected.start).toIso8601String(),
    'to': utc(selected.end)
        .add(const Duration(hours: 23, minutes: 59, seconds: 59))
        .toIso8601String(),
  };
}

String minorAmount(int value, String currency) {
  final digits = NumberFormat.currency(name: currency).decimalDigits!;
  final raw = value.toString().replaceFirst('-', '').padLeft(digits + 1, '0');
  final split = raw.length - digits;
  final format = NumberFormat.decimalPattern();
  final major = format.format(int.parse(raw.substring(0, split)));
  return '$currency ${value < 0 ? '-' : ''}$major${digits == 0 ? '' : format.symbols.DECIMAL_SEP + raw.substring(split)}';
}

int? payoutAvailable(P072ResultObligationCollection line) {
  final r = line.released_minor,
      s = line.reserved_minor,
      p = line.paid_minor,
      n = line.net_minor;
  if (line.line_id == null ||
      r == null ||
      s == null ||
      p == null ||
      n == null ||
      p < 0 ||
      s < p ||
      r < s ||
      n < r ||
      n <= 0) {
    return null;
  }
  if (line.line_state == 'PAID_OUT') return 0;
  return [
        'RELEASED',
        'AVAILABLE',
        'WITHDRAWAL_RESERVED',
      ].contains(line.line_state)
      ? r - s
      : null;
}

bool matchesPayout(
  P165Result receipt,
  P164Result page, {
  required String fee,
  required String line,
  required String beneficiary,
  required int amount,
  required String currency,
}) {
  if (page.has_more ||
      page.items.length != 1 ||
      amount <= 0 ||
      fee.isEmpty ||
      line.isEmpty ||
      beneficiary.isEmpty ||
      currency.isEmpty) {
    return false;
  }
  final entry = page.items.single;
  return receipt.id.isNotEmpty &&
      receipt.id == entry.id &&
      receipt.version > 0 &&
      entry.version >= receipt.version &&
      (entry.version > receipt.version || entry.state == receipt.state) &&
      receipt.obligation_id == fee &&
      entry.obligation_id == fee &&
      receipt.line_id == line &&
      entry.line_id == line &&
      receipt.beneficiary_id == beneficiary &&
      entry.beneficiary_id == beneficiary &&
      receipt.amount_minor == amount &&
      entry.amount_minor == amount &&
      receipt.currency == currency &&
      entry.currency == currency;
}

class FinancePanel extends StatefulWidget {
  const FinancePanel(
    this.gateway,
    this.user,
    this.firm,
    this.manage,
    this.reload, {
    super.key,
  });
  final Gateway gateway;
  final String user;
  final String? firm;
  final bool manage;
  final VoidCallback reload;
  @override
  State<FinancePanel> createState() => _FinanceState();
}

class _FinanceState extends State<FinancePanel> {
  DateTimeRange? range;
  int feePage = 0, payoutPage = 0;
  static const pageSize = 25;
  Widget history(
    Widget rows,
    String name,
    int index,
    bool more,
    ValueChanged<int> update,
  ) => Column(
    children: [
      rows,
      if (index > 0 || more)
        Wrap(
          crossAxisAlignment: WrapCrossAlignment.center,
          children: [
            TextButton(
              onPressed: index > 0
                  ? () => setState(() => update(index - 1))
                  : null,
              child: Text('Newer $name'),
            ),
            Semantics(liveRegion: true, child: Text('Page ${index + 1}')),
            TextButton(
              onPressed: more ? () => setState(() => update(index + 1)) : null,
              child: Text('Older $name'),
            ),
          ],
        ),
    ],
  );
  ManagerClient get sdk => widget.gateway.sdk;
  Json get scope => {'firm_id': ?widget.firm};
  Json get period => {...scope, if (range != null) ...statementDates(range!)};
  Future<void> financial(
    String name,
    String key,
    Future<void> Function(String) submit,
  ) async {
    final storage = widget.gateway.storage;
    final slot =
        '${widget.gateway.storageKey}.money.${widget.user}.${widget.firm}.$name';
    if (!_sending.add(slot)) throw const GatewayError(409, 'IN_PROGRESS');
    try {
      final existing = await storage.read(key: slot);
      if (existing == null) await storage.write(key: slot, value: key);
      if (!mounted) return;
      await submit(existing ?? key);
      await storage.delete(key: slot);
    } finally {
      _sending.remove(slot);
    }
  }

  Widget extras() => ExpansionTile(
    title: const Text('Request an additional service fee'),
    children: [
      const Text(
        'A new fee becomes payable only after the payer approves. Check existing fees before trying again.',
      ),
      _CursorPages<P002Result>(
        (page) => sdk.p002(
          query: P002Query({
            ...page,
            'manager_owner_id': widget.firm ?? widget.user,
            'view': 'ACTIVE',
          }),
        ),
        (p) => records(
          p.items
              .where((a) => a.state == 'ACTIVE' && a.firm_id == widget.firm)
              .map((a) {
                final c = a.terms.price.currency;
                return _CommandForm(
                  '${a.terms.service.name} · ${a.starts_on} · $c',
                  ['description', 'amount'],
                  const {},
                  (v, key) async {
                    final amount = inputMinor(v['amount'], c);
                    if (v['description'].toString().length > 300) {
                      throw const GatewayError(422, 'DESCRIPTION_TOO_LONG');
                    }
                    await financial('extra.${a.id}', key, (stable) async {
                      final response = await sdk.p071(
                        key: stable,
                        body: P071Body({
                          ...scope,
                          'agreement_id': a.id,
                          'expected_version_id': a.current_version_id,
                          'currency': c,
                          'amount_minor': amount,
                          'description': v['description'],
                        }),
                      );
                      if (response.agreement_id != a.id ||
                          response.agreement_version_id !=
                              a.current_version_id ||
                          response.amount_minor != amount ||
                          response.currency != c) {
                        throw const GatewayError(409, 'CHECK_FEE');
                      }
                    });
                  },
                  widget.reload,
                  key: ValueKey(a.id),
                );
              }),
        ),
        (data) => data.next_cursor,
        'agreements',
      ),
    ],
  );
  Widget destination() => ExpansionTile(
    title: const Text('Register a payout destination'),
    children: [
      const Text(
        'Use the recipient reference already verified with CosmicForge Pay. Never enter a bank account number.',
      ),
      _CommandForm(
        'Register destination',
        const ['currency', 'country_code', 'recipient_reference'],
        const {},
        (v, key) async {
          final c = v['currency'].toString().toUpperCase(),
              country = v['country_code'].toString().toUpperCase(),
              recipient = v['recipient_reference'].toString();
          if (!RegExp(r'^[A-Z]{3}$').hasMatch(c) ||
              !RegExp(r'^[A-Z]{2}$').hasMatch(country) ||
              recipient.length > 128) {
            throw const GatewayError(422, 'INVALID_RECIPIENT');
          }
          await financial('beneficiary.$c', key, (stable) async {
            final read = await sdk.p163(
              key: stable,
              body: P163Body({
                ...scope,
                'currency': c,
                'jurisdiction': country,
                'beneficiary_ref': recipient,
              }),
            );
            if (read.owner_id != (widget.firm ?? widget.user) ||
                read.currency != c) {
              throw const GatewayError(409, 'CHECK_DESTINATION');
            }
          });
        },
        widget.reload,
      ),
    ],
  );
  Future<void> choose() async {
    final now = DateTime.now();
    final r = await showDateRangePicker(
      context: context,
      firstDate: DateTime(now.year - 15),
      lastDate: now,
      initialDateRange: range,
    );
    if (mounted && r != null) setState(() => range = r);
  }

  @override
  Widget build(BuildContext context) => Card(
    child: ExpansionTile(
      leading: const Icon(Icons.account_balance_wallet_outlined),
      title: const Text('Fees & earnings'),
      children: [
        if (widget.manage) _ConfirmIdentity(sdk),
        if (widget.manage)
          ExpansionTile(
            title: const Text('Open an earnings wallet'),
            children: [
              const Text(
                'Verify yourself or the company first. A wallet can receive fees. Payouts need a separate destination and approval.',
              ),
              _CommandForm('Open wallet', const ['currency'], const {}, (
                v,
                key,
              ) async {
                final c = v['currency'].toString().toUpperCase();
                if (!RegExp(r'^[A-Z]{3}$').hasMatch(c)) {
                  throw const GatewayError(422, 'INVALID_CURRENCY');
                }
                await financial('wallet.$c', key, (stable) async {
                  final read = await sdk.p163(
                    key: stable,
                    body: P163Body({...scope, 'currency': c}),
                  );
                  if (read.owner_id != (widget.firm ?? widget.user) ||
                      read.currency != c) {
                    throw const GatewayError(409, 'CHECK_DESTINATION');
                  }
                });
              }, widget.reload),
            ],
          ),
        if (widget.manage) destination(),
        extras(),
        ExpansionTile(
          title: const Text('Earnings by currency'),
          children: [
            Load(
              () => sdk.p068(query: P068Query(scope)),
              (p) => Column(
                children: [
                  Text('Balance status · ${title(p.balances_status)}'),
                  if (p.fees.isEmpty) const Text('No fee activity.'),
                  for (final f in p.fees)
                    ListTile(
                      title: Text('${title(f.state)} · ${f.count}'),
                      subtitle: Text(
                        'Gross ${minorAmount(f.gross_minor, f.currency)}\nCommission ${minorAmount(f.commission_minor, f.currency)}\nNet ${minorAmount(f.net_minor, f.currency)}',
                      ),
                    ),
                ],
              ),
            ),
          ],
        ),
        ExpansionTile(
          title: const Text('Fee statements'),
          children: [
            TextButton.icon(
              onPressed: choose,
              icon: const Icon(Icons.date_range),
              label: const Text('Choose dates'),
            ),
            Load(
              key: ValueKey(range),
              () => sdk.p069(query: P069Query(period)),
              (p) => Column(
                children: [
                  Text(
                    '${p.period.from.substring(0, 10)} – ${p.period.to.substring(0, 10)} (UTC, inclusive)',
                  ),
                  if (p.lines.isEmpty) const Text('No fees for this period.'),
                  for (final l in p.lines)
                    ListTile(
                      title: Text('${title(l.charge_type)} · ${l.count}'),
                      subtitle: Text(
                        '${title(l.state)} · ${minorAmount(l.amount_minor, l.currency)}',
                      ),
                    ),
                ],
              ),
            ),
          ],
        ),
        ExpansionTile(
          title: const Text('Payout accounts'),
          children: [
            Load(
              () => sdk.p162(query: P162Query(scope)),
              (p) => records(
                p.items.map(
                  (w) => ListTile(
                    title: Text('${w.currency} · ${title(w.state)}'),
                    subtitle: Text(
                      w.payout_account_id == null
                          ? 'No destination verified'
                          : 'Destination ending ${suffix(w.payout_account_id!)}',
                    ),
                  ),
                ),
              ),
            ),
          ],
        ),
        ExpansionTile(
          title: const Text('Payout requests'),
          children: [
            Load(
              key: ValueKey('payouts-$payoutPage'),
              () => sdk.p164(
                query: P164Query({
                  ...scope,
                  'limit': pageSize,
                  'offset': pageSize * payoutPage,
                }),
              ),
              (p) => history(
                records(
                  p.items.map(
                    (x) => ListTile(
                      title: Text(minorAmount(x.amount_minor, x.currency)),
                      subtitle: Text(
                        '${title(x.state)} · ${when(x.created_at)}\n${payoutUpdate(x)}',
                      ),
                    ),
                  ),
                ),
                'payouts',
                payoutPage,
                p.has_more,
                (n) => payoutPage = n,
              ),
            ),
          ],
        ),
        Load(
          key: ValueKey('fees-$feePage'),
          () => sdk.p070(
            query: P070Query({
              ...scope,
              'limit': pageSize,
              'offset': pageSize * feePage,
            }),
          ),
          (p) => history(
            records(
              p.items.map(
                (f) => ExpansionTile(
                  key: ValueKey(f.id),
                  title: Text(minorAmount(f.amount_minor, f.currency)),
                  subtitle: Text('${title(f.state)} · due ${f.due_on}'),
                  children: [
                    Load(
                      () => sdk.p072(
                        query: P072Query(scope),
                        path: P072Path({'obligation_id': f.id}),
                      ),
                      detail,
                    ),
                  ],
                ),
              ),
            ),
            'fees',
            feePage,
            p.has_more,
            (n) => feePage = n,
          ),
        ),
      ],
    ),
  );
  String suffix(String s) => s.length < 4 ? '••••' : s.substring(s.length - 4);
  Widget detail(P072Result result) {
    final f = result.obligation,
        line = f.collection,
        available = payoutAvailable(line);
    return Column(
      children: [
        Text(f.description ?? title(f.charge_type)),
        SelectableText(f.id),
        for (final m in [
          ('Net', line.net_minor),
          ('Commission', line.commission_minor),
          ('Released', line.released_minor),
          ('Reserved including paid', line.reserved_minor),
          ('Paid', line.paid_minor),
          ('Refunded', line.refunded_minor),
          ('Available', available),
        ])
          if (m.$2 != null)
            ListTile(
              title: Text(m.$1),
              subtitle: Text(minorAmount(m.$2!, f.currency)),
            ),
        if (line.read_at != null) Text('Checked ${when(line.read_at!)}'),
        if (line.allocation_id != null)
          NativeDecision('Refresh payment status', (key) async {
            await check(f.id, key);
          }, widget.reload),
        for (final event in result.history)
          ListTile(
            title: Text(title(event.to_state)),
            subtitle: Text(when(event.created_at)),
          ),
        if (widget.manage)
          Load(
            () => sdk.p164(query: P164Query({...scope, 'obligation_id': f.id})),
            (p) {
              final current = p.items
                  .where((x) => x.obligation_id == f.id)
                  .firstOrNull;
              if (current != null) {
                return ListTile(
                  title: Text('Payout · ${title(current.state)}'),
                  subtitle: SelectableText(payoutUpdate(current)),
                );
              }
              if (f.state != 'SETTLED' || available == null || available <= 0) {
                return const SizedBox.shrink();
              }
              return Load(() => sdk.p162(query: P162Query(scope)), (w) {
                final destination = w.items
                    .where(
                      (x) =>
                          x.currency == f.currency &&
                          x.state == 'PAYOUT_READY' &&
                          x.payout_account_id != null,
                    )
                    .firstOrNull;
                final account = destination?.payout_account_id;
                if (destination == null || account == null) {
                  return const Text('A verified payout account is required.');
                }
                return Column(
                  children: [
                    const Text(
                      'Requires separate approval. Check Payout requests before retrying.',
                    ),
                    NativeDecision(
                      'Request ${minorAmount(available, f.currency)} to account ending ${suffix(account)}',
                      (key) =>
                          request(f, account, destination.id, available, key),
                      widget.reload,
                    ),
                  ],
                );
              });
            },
          ),
      ],
    );
  }

  Future<P073Result> check(String id, String key) => sdk.p073(
    key: key,
    query: P073Query(scope),
    path: P073Path({'obligation_id': id}),
  );
  Future<void> request(
    P072ResultObligation fee,
    String account,
    String beneficiary,
    int amount,
    String key,
  ) async {
    final g = widget.gateway;
    final ref =
        '${g.storageKey}.payout.${widget.user}.${widget.firm}.${fee.id}';
    final saved = await g.storage.read(key: ref);
    final stable = saved ?? key;
    if (saved == null) await g.storage.write(key: ref, value: stable);
    final read = await check(fee.id, intent());
    final live = P072ResultObligationCollection(read.collection.data);
    if (!mounted ||
        read.id != fee.id ||
        read.agreement_id != fee.agreement_id ||
        read.agreement_version_id != fee.agreement_version_id ||
        read.state != 'SETTLED' ||
        live.line_id == null ||
        read.currency != fee.currency ||
        live.line_id != fee.collection.line_id ||
        payoutAvailable(live) != amount) {
      throw const GatewayError(409, 'REVIEW_AGAIN');
    }
    final previous = await sdk.p164(
      query: P164Query({...scope, 'obligation_id': fee.id}),
    );
    if (!mounted || previous.has_more || previous.items.isNotEmpty) {
      throw const GatewayError(409, 'PAYOUT_REVIEW');
    }
    try {
      final receipt = await sdk.p165(
        key: stable,
        body: P165Body({
          ...scope,
          'obligation_id': fee.id,
          'expected_line_id': live.line_id,
          'expected_amount_minor': amount,
          'expected_currency': fee.currency,
          'expected_payout_account_id': account,
        }),
      );
      final history = await sdk.p164(
        query: P164Query({...scope, 'obligation_id': fee.id}),
      );
      if (!matchesPayout(
        receipt,
        history,
        fee: fee.id,
        line: live.line_id!,
        beneficiary: beneficiary,
        amount: amount,
        currency: fee.currency,
      )) {
        throw const GatewayError(409, 'PAYOUT_REVIEW');
      }
    } on GatewayError catch (e) {
      if ([400, 403, 404, 422].contains(e.status)) rethrow;
      throw const GatewayError(409, 'PAYOUT_REVIEW');
    }
  }
}

// Preserve the original signed formula. Older versions omit the unit label.
String priceFormula(String? formula, String code) {
  if (formula == null || formula.isEmpty) return '';
  String amount(String raw) {
    final value = int.tryParse(raw);
    return value == null ? 'Unavailable' : minorAmount(value, code);
  }

  final fixed = RegExp(
    r'^((?:\d+ × )?\d+(?: \+ (?:\d+ × )?\d+)*) = (\d+) ([A-Z]{3})(?: minor units)?$',
  ).firstMatch(formula);
  if (fixed != null) {
    if (fixed[3] != code) return 'Currency mismatch';
    final terms = fixed[1]!
        .split(' + ')
        .map(
          (part) =>
              part.replaceFirstMapped(RegExp(r'\d+$'), (m) => amount(m[0]!)),
        );
    return '${terms.join(' + ')} = ${amount(fixed[2]!)}';
  }
  if (RegExp(r'^\d+ bp × ').hasMatch(formula)) {
    return formula.replaceAllMapped(
      RegExp(r'(minimum|cap) (\d+)(?: ([A-Z]{3}) minor units)?'),
      (v) => v[3] != null && v[3] != code
          ? 'Currency mismatch'
          : '${v[1]!} ${amount(v[2]!)}',
    );
  }
  return formula;
}
