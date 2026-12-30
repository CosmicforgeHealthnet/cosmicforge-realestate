part of 'owner_operations.dart';

class _DepositPanel extends StatefulWidget {
  const _DepositPanel({
    required this.host,
    required this.deposit,
    required this.save,
    required this.refresh,
  });
  final _TenancyControls host;
  final HeldDeposit deposit;
  final Future<void> Function(LeaseTask, _LeaseInput, String, String) save;
  final VoidCallback refresh;
  @override
  State<_DepositPanel> createState() => _DepositState();
}

class _DepositState extends State<_DepositPanel> {
  final items = <DepositLine>[];
  String reason = 'DAMAGE', description = '', amount = '';
  String? file, error;
  bool adding = false;
  OwnerTenancy get lease => widget.host.lease;
  HeldDeposit get row => widget.deposit;
  int get total => items.fold(0, (n, d) => n + d.minor);
  String money(int v) => formatAmount(row.currency, v);
  void reset() {
    setState(() {
      amount = description = '';
      reason = 'DAMAGE';
      file = error = null;
      adding = false;
    });
  }

  void add() {
    final minor = leaseMinor(amount, row.currency);
    if (minor == null || minor < 1 || minor > row.amount - total) {
      setState(
        () => error = 'Enter a positive amount within the remaining deposit.',
      );
      return;
    }
    if (file == null || description.isEmpty) {
      setState(
        () => error =
            'Describe this item and attach evidence that has passed scanning.',
      );
      return;
    }
    items.add(DepositLine(reason, description, minor, [file!]));
    reset();
  }

  Future<void> propose() async {
    final current = await widget.host.run(
      (s) => widget.host.api.tenancySection(s, lease, LeasePanel.moveOut),
    );
    if (current == null || !mounted) return;
    if (current is! MoveOutRecord || current.status != 'INSPECTED') {
      setState(
        () => error =
            'Finish the departure inspection before proposing settlement.',
      );
      return;
    }
    await widget.save(
      LeaseTask.settle,
      row.proposal(items),
      'Propose settlement',
      'Personal workspace · Agreement ${lease.agreement}\nDeposit ${row.id}\nDeductions ${money(total)}\nProposed return ${money(row.amount - total)}\nThe payment service confirms the final release.',
    );
  }

  @override
  Widget build(BuildContext context) => Column(
    crossAxisAlignment: CrossAxisAlignment.stretch,
    children: [
      Text(
        'Deposit · ${displayWords(row.status)}',
        style: Theme.of(context).textTheme.titleMedium,
      ),
      if (!adding && items.isEmpty)
        TextButton(
          onPressed: widget.refresh,
          child: const Text('Refresh deposit'),
        ),
      for (final e in {
        'Agreed deposit': row.amount,
        'Funding confirmed': row.funded,
        'Deductions proposed': row.proposed,
        'Disputed': row.disputed,
        'Release confirmed': row.released,
        if (row.award != null) 'Owner award on dispute': row.award!,
      }.entries)
        ListTile(
          contentPadding: EdgeInsets.zero,
          title: Text(e.key),
          subtitle: Text(money(e.value)),
        ),
      Text('Release window · ${row.days} days after move-out'),
      if (row.due.isNotEmpty) Text('Tenant response due ${row.due}'),
      if (row.response.isNotEmpty)
        Text('Tenant response · ${displayWords(row.response)}'),
      for (final line in row.lines)
        ListTile(
          contentPadding: EdgeInsets.zero,
          title: Text('${displayWords(line.code)} · ${money(line.minor)}'),
          subtitle: Text('${line.description} · ${line.media.length} attached'),
        ),
      if (row.canConcede)
        OutlinedButton(
          onPressed: () => widget.save(
            LeaseTask.concede,
            {},
            'Concede disputed deductions',
            'Personal workspace · Deposit ${row.id}\nGive up the disputed ${money(row.disputed)}. This decision is final.',
          ),
          child: const Text('Concede disputed deductions'),
        ),
      if (row.status == 'HELD' && lease.status == 'MOVE_OUT_PENDING') ...[
        const Text(
          'Review settlement after the departure inspection. The tenant may dispute deductions.',
        ),
        for (final line in items)
          ListTile(
            contentPadding: EdgeInsets.zero,
            title: Text('${displayWords(line.code)} · ${money(line.minor)}'),
            subtitle: Text(line.description),
            trailing: IconButton(
              tooltip: 'Remove deduction',
              onPressed: () => setState(() => items.remove(line)),
              icon: const Icon(Icons.remove_circle_outline),
            ),
          ),
        if (adding) ...[
          _Choice(
            label: 'Reason',
            choices: const [
              'DAMAGE',
              'MISSING_ITEM',
              'CLEANING',
              'UNPAID_RENT',
              'UTILITY_BALANCE',
              'OTHER',
            ],
            value: reason,
            onChanged: (v) => setState(() => reason = v),
          ),
          TextField(
            decoration: const InputDecoration(
              labelText: 'Deduction description',
            ),
            maxLength: 500,
            onChanged: (v) => description = v.trim(),
          ),
          TextField(
            decoration: InputDecoration(labelText: 'Amount · ${row.currency}'),
            keyboardType: const TextInputType.numberWithOptions(decimal: true),
            onChanged: (v) => amount = v.trim(),
          ),
          _AgreementFile(
            parent: widget.host,
            label: 'Deduction evidence',
            ready: (v) => setState(() => file = v),
          ),
          FilledButton(
            onPressed: file == null ? null : add,
            child: const Text('Include deduction'),
          ),
          TextButton(onPressed: reset, child: const Text('Discard item')),
        ] else ...[
          if (items.length < 50 && total < row.amount)
            OutlinedButton(
              onPressed: () => setState(() => adding = true),
              child: const Text('Add deduction'),
            ),
          Text(
            'Deductions · ${money(total)}\nProposed return · ${money(row.amount - total)}',
          ),
          FilledButton(
            onPressed: propose,
            child: const Text('Propose settlement'),
          ),
        ],
        if (error != null)
          Semantics(
            liveRegion: true,
            child: Text(
              error!,
              style: TextStyle(color: Theme.of(context).colorScheme.error),
            ),
          ),
      ],
    ],
  );
}
