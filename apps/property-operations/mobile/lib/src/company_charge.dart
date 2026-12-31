part of 'professional_services.dart';

class _CompanyCharge extends StatefulWidget {
  const _CompanyCharge(this.area, this.c, this.use);
  final ProfessionalServices area;
  final InvoiceCharge c;
  final ValueChanged<String> use;
  @override
  State<_CompanyCharge> createState() => _CompanyChargeState();
}

class _CompanyChargeState extends State<_CompanyCharge> {
  final reference = TextEditingController(), reason = TextEditingController();
  ChargeApproval? current;
  CompanyChargeAction mode = CompanyChargeAction.read;
  String? error, key, intent;
  bool consent = false, busy = false;
  @override
  void dispose() {
    reference.dispose();
    reason.dispose();
    super.dispose();
  }

  void change(CompanyChargeAction next) {
    reason.clear();
    setState(() {
      mode = next;
      error = null;
      consent = false;
      if (mode == CompanyChargeAction.request) {
        current = null;
        reference.clear();
      }
    });
  }

  Future<void> submit() async {
    final text = reason.text.trim();
    final read = mode == CompanyChargeAction.read;
    if (busy || !read && !consent) {
      return;
    }
    if (read && reference.text.trim().length != 36 ||
        !read && text.length < 3) {
      setState(
        () => error = read
            ? 'Enter the full approval reference.'
            : 'Give a reason with at least three characters.',
      );
      return;
    }
    final command = jsonEncode([
      mode.name,
      reference.text.trim(),
      current?.version,
      widget.c.id,
      widget.c.digest,
      text,
    ]);
    if (key != command) {
      intent = widget.area.api.newRequestReference();
      key = command;
    }
    setState(() {
      busy = true;
      error = null;
      if (read) {
        current = null;
      }
    });
    final session = widget.area.session;
    await session.waitUntilIdle();
    if (!mounted) {
      return;
    }
    final result = await session.scopedRequest(
      widget.area.workspace,
      (s) => widget.area.api.companyReview(
        s,
        widget.area.workspace,
        widget.c,
        mode,
        reference: read ? reference.text.trim() : current?.id,
        version: current?.version,
        intent: intent,
        reason: text,
      ),
      write: !read,
    );
    if (!mounted) {
      return;
    }
    setState(() {
      busy = false;
      if (result == null) {
        error =
            'No confirmation. Check the approval reference, authority and current terms.';
      } else {
        current = result;
        reference.text = result.id;
        mode = CompanyChargeAction.read;
        consent = false;
        reason.clear();
      }
    });
  }

  @override
  Widget build(BuildContext context) => Card(
    child: Padding(
      padding: const EdgeInsets.all(14),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Text(
            'Independent company approval',
            style: Theme.of(context).textTheme.titleMedium,
          ),
          const Text(
            'A different authorised member must review the exact charge. A company decision does not initiate payment.',
          ),
          if (current case final a?) ...[
            Text(
              '${displayWords(a.state)} · ${formatAmount(widget.c.raw["currency"], widget.c.amount)}',
            ),
            SelectableText('Approval reference · ${a.id}'),
            SelectableText('Requested by · ${a.requester}'),
            Text('Deadline · ${a.deadline.toLocal()}'),
            if (a.level < a.levels.length)
              Text(
                'Level ${a.level + 1} · ${a.levels[a.level]["capability"]} · ${a.levels[a.level]["count"]} required',
              ),
            if (a.reason != null) Text(a.reason!),
            if (mode == CompanyChargeAction.read &&
                a.reason != null &&
                a.state == 'PENDING') ...[
              OutlinedButton(
                onPressed: busy
                    ? null
                    : () => change(CompanyChargeAction.approve),
                child: const Text('Support request'),
              ),
              TextButton(
                onPressed: busy
                    ? null
                    : () => change(CompanyChargeAction.reject),
                child: const Text('Reject request'),
              ),
            ],
            if (mode == CompanyChargeAction.read && a.state == 'APPROVED')
              FilledButton(
                onPressed: busy ? null : () => widget.use(a.id),
                child: const Text('Use approval for charge'),
              ),
          ],
          if (mode == CompanyChargeAction.read)
            TextField(
              controller: reference,
              enabled: !busy,
              maxLength: 36,
              decoration: const InputDecoration(
                labelText: 'Company approval reference',
              ),
            )
          else ...[
            TextField(
              controller: reason,
              enabled: !busy,
              maxLength: 2000,
              minLines: 2,
              maxLines: 5,
              decoration: const InputDecoration(
                labelText: 'Reason for this decision',
              ),
            ),
            CheckboxListTile(
              value: consent,
              onChanged: busy
                  ? null
                  : (v) => setState(() => consent = v ?? false),
              title: const Text(
                'I reviewed this company request and my authority to proceed.',
              ),
            ),
          ],
          Semantics(
            container: true,
            liveRegion: true,
            child: Text(error ?? ''),
          ),
          if (busy) const LinearProgressIndicator(),
          OutlinedButton(
            onPressed: busy || mode != CompanyChargeAction.read && !consent
                ? null
                : submit,
            child: Text(switch (mode) {
              CompanyChargeAction.read => 'Check request',
              CompanyChargeAction.request => 'Submit approval request',
              CompanyChargeAction.approve => 'Confirm support',
              CompanyChargeAction.reject => 'Confirm rejection',
            }),
          ),
          TextButton(
            onPressed: busy
                ? null
                : () => change(
                    mode == CompanyChargeAction.read
                        ? CompanyChargeAction.request
                        : CompanyChargeAction.read,
                  ),
            child: Text(
              mode == CompanyChargeAction.read
                  ? 'Request company approval'
                  : 'Cancel',
            ),
          ),
        ],
      ),
    ),
  );
}
