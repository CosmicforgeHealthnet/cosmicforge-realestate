part of 'supply.dart';

extension _CompanyExpense on _SupplyState {
  Future<void> checkExpense(SupplyExpense exposure) => run(() async {
    if (proof ||
        expense?.request != null ||
        expense != null && !expenseConsent) {
      throw Problem.invalid;
    }
    final reason = v('expense');
    if (reason.length < 3 || utf8.encode(reason).length > 2000) {
      throw Problem.invalid;
    }
    final fresh = await account((s) => api.verifyExpense(s, site, exposure));
    final sig = jsonEncode([
      site.place.source,
      fresh.operation,
      reason,
      expense?.id,
      expense?.version,
      expense?.digest,
    ]);
    if (signature != sig) {
      signature = sig;
      intent = api.newIntent();
    }
    final result = await session.scopedRequest(
      widget.workspace,
      (s) => api.expense(s, site, fresh, reason, intent!, preview: expense),
    );
    if (!active) return;
    if (result == null) {
      if (session.problem == Problem.conflict) {
        expense = null;
        expenseConsent = false;
      }
      throw session.problem ?? Problem.denied;
    }
    expense = result;
    intent = signature = null;
    expenseConsent = false;
    message = result.request == null
        ? 'Review the policy before sending the request.'
        : '${_words(result.state!)} · ${result.request}';
  });

  Widget expensePanel(SupplyExpense exposure) {
    final current = expense;
    return ExpansionTile(
      key: PageStorageKey(exposure.id + exposure.version.toString()),
      title: const Text('Request independent company approval'),
      subtitle: Text(
        '${_words(exposure.decision)} · ${_money(exposure.amount)} · Revision ${exposure.version}',
      ),
      children: [
        if (current?.request != null) ...[
          SelectableText('${_words(current!.state!)} · ${current.request}'),
          const Text(
            'Track the request under My authority. Once approved, use this reference to confirm the decision separately.',
          ),
        ] else ...[
          TextField(
            enabled: !busy,
            controller: fields.putIfAbsent(
              'expense',
              () => TextEditingController(),
            ),
            decoration: const InputDecoration(
              labelText: 'Reason for company approval',
            ),
            onChanged: (_) {
              if (expense != null) {
                update(() {
                  expense = null;
                  expenseConsent = false;
                  message = null;
                });
              }
            },
          ),
          if (current != null) ...[
            title('Expense policy · Revision ${current.version}'),
            for (final (i, l) in current.levels.indexed)
              Text('Level ${i + 1} · ${l["count"]} × ${l["capability"]} · MFA'),
            CheckboxListTile(
              value: expenseConsent,
              onChanged: busy
                  ? null
                  : (v) => update(() => expenseConsent = v ?? false),
              title: const Text(
                'I reviewed the amount and approval requirements. This sends a request for review only.',
              ),
            ),
          ],
          FilledButton(
            onPressed: busy || proof || current != null && !expenseConsent
                ? null
                : () => checkExpense(exposure),
            child: Text(
              current == null
                  ? 'Check approval policy'
                  : 'Send for independent review',
            ),
          ),
        ],
      ],
    );
  }
}
