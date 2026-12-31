part of 'owner_operations.dart';

typedef _LeaseInput = Map<String, dynamic>;

abstract interface class _DocumentHost {
  Gateway get api;
  Future<T?> Function<T>(Future<T> Function(Session)) get run;
  ValueChanged<bool> get picking;
  ValueChanged<VoidCallback?> get cancel;
}

class _AgreementControls extends StatefulWidget implements _DocumentHost {
  const _AgreementControls({
    super.key,
    required this.row,
    required this.property,
    required this.run,
    required this.api,
    required this.send,
    required this.picking,
    required this.cancel,
  });
  final LeaseAgreement? row;
  final String property;
  @override
  final Gateway api;
  @override
  final Future<T?> Function<T>(Future<T> Function(Session)) run;
  final Future<void> Function(AgreementAction, _LeaseInput) send;
  @override
  final ValueChanged<bool> picking;
  @override
  final ValueChanged<VoidCallback?> cancel;
  @override
  State<_AgreementControls> createState() => _LeaseState();
}

class _LeaseState extends State<_AgreementControls> {
  List<AgreementVersion>? history;
  String method = 'OFFLINE', reason = '', note = '';
  bool editing = false, parties = false;
  final signed = <String, DateTime>{};
  final proofs = <String, String?>{};
  Future<void> confirm(
    String title,
    String message,
    AgreementAction action, [
    _LeaseInput data = const {},
  ]) async {
    final yes = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: Text(title),
        content: Text(message),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(ctx, false),
            child: const Text('Go back'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(ctx, true),
            child: Text(title),
          ),
        ],
      ),
    );
    if (yes == true && mounted) await widget.send(action, data);
  }

  Future<void> signedAt(String key) async {
    final now = DateTime.now();
    final d = await showDatePicker(
      context: context,
      initialDate: signed[key] ?? now,
      firstDate: DateTime(1900),
      lastDate: now,
    );
    if (!mounted || d == null) return;
    final t = await showTimePicker(
      context: context,
      initialTime: TimeOfDay.fromDateTime(signed[key] ?? now),
    );
    if (!mounted || t == null) return;
    final date = DateTime(d.year, d.month, d.day, t.hour, t.minute);
    if (date.isAfter(DateTime.now())) {
      ScaffoldMessenger.of(context).showSnackBar(
        const SnackBar(content: Text('Select a signing time in the past.')),
      );
      return;
    }
    setState(() => signed[key] = date);
  }

  Widget party(LeaseAgreement row, _LeaseInput person) {
    final id = person['id'] as String;
    final status = row.signatures[id];
    final name = person['display_name'] as String;
    final date = signed[id];
    return Column(
      key: ValueKey(id),
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        ListTile(
          contentPadding: EdgeInsets.zero,
          title: Text(name),
          subtitle: Text(
            [
              displayWords(person['role']),
              displayWords(person['party_domain']),
              if (status != null)
                displayWords(status)
              else if (person['sign_required'] == true)
                'Signature required',
            ].join(' · '),
          ),
          trailing: status == 'SIGNED'
              ? const Icon(Icons.verified_outlined)
              : null,
        ),
        if (status == 'AWAITING_CONFIRMATION')
          const Text(
            'Waiting for this signer to confirm independently in Marketplace.',
          ),
        if (row.permits(AgreementAction.proof) &&
            ['PENDING', 'AWAITING_CONFIRMATION'].contains(status))
          ExpansionTile(
            tilePadding: EdgeInsets.zero,
            maintainState: true,
            title: Text(
              status == 'PENDING'
                  ? 'Record signed page'
                  : 'Replace signed page',
            ),
            children: [
              _AgreementFile(
                parent: widget,
                label: 'Signed page for $name',
                ready: (v) => setState(() => proofs[id] = v),
              ),
              TextButton.icon(
                icon: const Icon(Icons.schedule),
                onPressed: () => signedAt(id),
                label: Text(
                  date == null
                      ? 'Choose signing date and time'
                      : 'Signed on ${MaterialLocalizations.of(context).formatMediumDate(date)} · ${TimeOfDay.fromDateTime(date).format(context)}',
                ),
              ),
              FilledButton(
                onPressed: date == null || proofs[id] == null
                    ? null
                    : () => confirm(
                        'Record signature',
                        'I checked the signed page and signing time for $name. Marketplace signers must confirm separately.',
                        AgreementAction.proof,
                        {
                          'participant_id': id,
                          'signed_at': date.toUtc().toIso8601String(),
                          'evidence_media_id': proofs[id],
                        },
                      ),
                child: const Text('Record signature'),
              ),
            ],
          ),
      ],
    );
  }

  Widget version(AgreementVersion v) {
    final t = v.terms;
    final currency = t['currency'] as String;
    return Card(
      child: Padding(
        padding: const EdgeInsets.all(14),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(
              'Version ${v.number} · ${displayWords(t['frequency'])}',
              style: Theme.of(context).textTheme.labelLarge,
            ),
            Text(
              formatAmount(currency, t['rent_minor']),
              style: Theme.of(context).textTheme.headlineSmall,
            ),
            Text('From ${t['start_date']} · ${t['term_months']} months'),
            Text(
              'Due on day ${t['due_day']} · ${displayWords(t['rent_collection'])}',
            ),
            Text(
              'Deposit · ${displayWords(t['deposit_handling'])}${t['deposit_minor'] == null ? '' : ' · ${formatAmount(currency, t['deposit_minor'])}'}',
            ),
            if (v.note.isNotEmpty) Text(v.note),
            ExpansionTile(
              tilePadding: EdgeInsets.zero,
              title: const Text('All terms and references'),
              children: [
                for (final entry in {
                  ...t,
                  ...?(t['commercial'] as _LeaseInput?),
                  'template': ?v.template,
                  'document': ?v.document,
                }.entries)
                  if (entry.key != 'commercial')
                    ListTile(
                      contentPadding: EdgeInsets.zero,
                      title: Text(
                        displayWords(
                          entry.key.replaceFirst(RegExp(r'_minor$'), ''),
                        ),
                      ),
                      subtitle: SelectableText(
                        entry.key.endsWith('_minor') && entry.value is int
                            ? formatAmount(currency, entry.value)
                            : entry.value is List
                            ? entry.value.join(' · ')
                            : entry.value.toString(),
                      ),
                    ),
              ],
            ),
          ],
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final row = widget.row;
    if (row == null || editing) {
      return Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          if (editing)
            TextButton(
              onPressed: () => setState(() => editing = false),
              child: const Text('Discard changes'),
            ),
          _LeaseEditor(parent: widget),
        ],
      );
    }
    if (parties) {
      return Column(
        children: [
          TextButton(
            onPressed: () => setState(() => parties = false),
            child: const Text('Discard changes'),
          ),
          _PartyEditor(
            row: row,
            save: (people) => confirm(
              'Save parties',
              'Replace the existing parties and signature requirements for ${row.title}?',
              AgreementAction.parties,
              {'participants': people},
            ),
          ),
        ],
      );
    }
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Text(
          displayWords(row.kind),
          style: Theme.of(context).textTheme.titleLarge,
        ),
        if (row.revision case final revision?) version(revision),
        if (row.tenancy.isNotEmpty) SelectableText('Tenancy · ${row.tenancy}'),
        if (row.offer.isNotEmpty) SelectableText('Offer · ${row.offer}'),
        if (row.reason.isNotEmpty) Text(displayWords(row.reason)),
        OutlinedButton.icon(
          icon: const Icon(Icons.history),
          onPressed: () async {
            if (history != null) {
              setState(() => history = null);
              return;
            }
            final value = await widget.run(
              (s) => widget.api.agreementHistory(s, row),
            );
            if (mounted) setState(() => history = value);
          },
          label: Text(history == null ? 'Version history' : 'Hide history'),
        ),
        if (history?.isEmpty == true)
          const Text('No earlier versions returned.'),
        for (final v in history ?? <AgreementVersion>[]) version(v),
        const Divider(height: 28),
        Text(
          'Parties and signatures',
          style: Theme.of(context).textTheme.titleMedium,
        ),
        for (final p in row.people) party(row, p),
        if (row.permits(AgreementAction.parties))
          OutlinedButton(
            onPressed: () => setState(() => parties = true),
            child: const Text('Edit parties'),
          ),
        if (row.permits(AgreementAction.edit)) ...[
          FilledButton.tonal(
            onPressed: () => setState(() => editing = true),
            child: const Text('Edit draft'),
          ),
          if (!row.permits(AgreementAction.review))
            const Text(
              'Choose an active template and attach the completed document before sharing for review.',
            ),
        ],
        if (row.permits(AgreementAction.review))
          FilledButton(
            onPressed: () => confirm(
              'Share for review',
              'Share the saved version ${row.revision!.number} with the other party?',
              AgreementAction.review,
            ),
            child: const Text('Share for review'),
          ),
        if (row.permits(AgreementAction.sign)) ...[
          TextButton(
            onPressed: () => confirm(
              'Return to draft',
              'Stop this review and reopen the saved terms for editing?',
              AgreementAction.reopen,
            ),
            child: const Text('Return to draft'),
          ),
          _Choice(
            label: 'Signing method',
            choices: const ['OFFLINE', 'ESIGN'],
            value: method,
            onChanged: (v) => setState(() => method = v),
          ),
          Text(
            method == 'ESIGN'
                ? 'Electronic signing needs an available provider and an email for each signer.'
                : 'Each signer needs a signed page. Marketplace signers confirm separately.',
          ),
          FilledButton(
            onPressed: () => confirm(
              'Request signatures',
              'Freeze the current version for ${displayWords(method)} signing with these parties?',
              AgreementAction.sign,
              {'method': method},
            ),
            child: const Text('Request signatures'),
          ),
        ],
        if (row.permits(AgreementAction.activate))
          FilledButton(
            onPressed: () => confirm(
              'Activate agreement',
              'I checked all signatures, dates, rent and deposit terms for ${row.title}. Make this agreement effective and apply its obligations.',
              AgreementAction.activate,
            ),
            child: const Text('Activate agreement'),
          ),
        if (row.permits(AgreementAction.cancel))
          ExpansionTile(
            title: const Text('Cancel agreement'),
            maintainState: true,
            children: [
              TextField(
                maxLength: 64,
                onChanged: (v) =>
                    setState(() => reason = v.trim().toUpperCase()),
                decoration: const InputDecoration(
                  labelText: 'Reason code',
                  hintText: 'TERMS_CHANGED',
                ),
              ),
              TextField(
                maxLength: 1000,
                onChanged: (v) => note = v.trim(),
                decoration: const InputDecoration(
                  labelText: 'Additional context',
                ),
              ),
              OutlinedButton(
                onPressed: RegExp(r'^[A-Z][A-Z0-9_]{1,63}$').hasMatch(reason)
                    ? () => confirm(
                        'Cancel agreement',
                        'Stop this agreement and any signing requests for ${row.title}?',
                        AgreementAction.cancel,
                        {
                          'reason_code': reason,
                          if (note.isNotEmpty) 'note': note,
                        },
                      )
                    : null,
                child: const Text('Cancel agreement'),
              ),
            ],
          ),
      ],
    );
  }
}

class _AgreementFile extends StatefulWidget {
  const _AgreementFile({
    this.kind,
    required this.parent,
    required this.label,
    required this.ready,
  });
  final String? kind;
  final _DocumentHost parent;
  final String label;
  final ValueChanged<String?> ready;
  @override
  State<_AgreementFile> createState() => _FileState();
}

class _FileState extends State<_AgreementFile> {
  CancelToken? transfer;
  double progress = 0;
  String? id, completion, error;
  Scan? scan;
  final intents = <String, String>{};
  @override
  void dispose() {
    transfer?.cancel();
    super.dispose();
  }

  Future<void> choose() async {
    final p = widget.parent;
    try {
      final file = await pickProof(p.picking, () => mounted);
      if (file == null || !mounted) return;
      if ((widget.kind == 'STAY_PHOTO' ||
              widget.kind == 'METER_READING' ||
              widget.kind == 'REPAIR_PHOTO') &&
          !file.mime.startsWith('image/')) {
        setState(() => error = 'Select a JPEG or PNG photo.');
        return;
      }
      final token = CancelToken();
      widget.ready(null);
      setState(() {
        error = null;
        transfer = token;
        progress = 0;
        id = null;
        completion = null;
        scan = null;
      });
      p.cancel(token.cancel);
      final media = await p.run(
        (s) => p.api.uploadProof(
          s,
          p is _DisputesState ||
                  p is _RightsState ||
                  p is _TitleState ||
                  p is _ClosingState ||
                  p is _SaleRoomState ||
                  p is UtilityLedger ||
                  p is ServiceCharges ||
                  p is _RepairControls ||
                  p is _StayControls
              ? widget.kind!
              : p is _ClaimState
              ? 'PROPERTY_CLAIM'
              : p is _AgreementControls
              ? 'AGREEMENT'
              : 'TENANCY',
          file,
          intents['${file.digest}/${file.name}'] ??= p.api.newIntent(),
          token,
          (n, max) {
            if (mounted && max > 0) setState(() => progress = n / max);
          },
        ),
      );
      if (!mounted) return;
      p.cancel(null);
      setState(() => transfer = null);
      if (media == null || token.isCancelled) {
        setState(
          () => error = token.isCancelled
              ? 'Upload cancelled.'
              : 'Select the same document to retry.',
        );
        return;
      }
      id = media;
      completion = p.api.newIntent();
      await check();
    } catch (_) {
      if (mounted) {
        p.cancel(null);
        setState(() {
          transfer = null;
          error = 'Choose a PDF, JPEG or PNG up to 15 MB and retry.';
        });
      }
    }
  }

  Future<void> check() async {
    final p = widget.parent;
    final result = await p.run(
      (s) => p.api.checkMedia(
        s,
        id!,
        completion: completion,
        canonical: p is _ClaimState,
      ),
    );
    if (!mounted || result == null) return;
    setState(() {
      scan = result;
      completion = null;
      error = null;
    });
    widget.ready(
      result.status == 'READY' &&
              ((widget.parent is! _RightsState &&
                      widget.parent is! _TitleState &&
                      widget.kind != 'DISPUTE_EVIDENCE' &&
                      widget.kind != 'SALE_EVIDENCE') ||
                  result.scan == 'CLEAN')
          ? result.id
          : null,
    );
  }

  @override
  Widget build(BuildContext context) => Column(
    crossAxisAlignment: CrossAxisAlignment.stretch,
    children: [
      OutlinedButton.icon(
        icon: const Icon(Icons.upload_file),
        onPressed: choose,
        label: Text(widget.label),
      ),
      if (transfer != null) LinearProgressIndicator(value: progress),
      if (error != null) Text(error!),
      if (scan case final s?)
        Text('Document · ${displayWords(s.status)} · ${displayWords(s.scan)}'),
      if (id != null &&
          (scan?.status != 'READY' ||
              (widget.parent is _RightsState ||
                      widget.parent is _TitleState ||
                      widget.kind == 'DISPUTE_EVIDENCE' ||
                      widget.kind == 'SALE_EVIDENCE') &&
                  scan?.scan != 'CLEAN'))
        TextButton(
          onPressed: check,
          child: Text(
            completion == null ? 'Check scan status' : 'Retry confirmation',
          ),
        ),
    ],
  );
}
