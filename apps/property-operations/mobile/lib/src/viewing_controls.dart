part of 'owner_operations.dart';

class _ViewingControls extends StatefulWidget {
  const _ViewingControls({
    super.key,
    required this.row,
    required this.send,
    required this.reload,
  });
  final Viewing row;
  final Future<void> Function(VisitAction, Map<String, dynamic>) send;
  final VoidCallback reload;
  @override
  State<_ViewingControls> createState() => _ViewingState();
}

class _ViewingState extends State<_ViewingControls>
    with WidgetsBindingObserver {
  Viewing get r => widget.row;
  late final notes = TextEditingController(text: r.notes);
  final consent = TextEditingController(),
      access = TextEditingController(),
      hostId = TextEditingController(),
      feedback = TextEditingController();
  late String host = r.host;
  String reason = 'CHOOSE_REASON', rating = 'NO_RATING';
  bool safety = false;
  DateTime? from, to;
  String? error;
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    hostId.text = r.reference;
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state != AppLifecycleState.resumed) access.clear();
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    for (final c in [notes, consent, access, hostId, feedback]) {
      c.dispose();
    }
    super.dispose();
  }

  String date(DateTime value) {
    final local = value.toLocal();
    return '${MaterialLocalizations.of(context).formatMediumDate(local)} · ${TimeOfDay.fromDateTime(local).format(context)}';
  }

  Future<void> pick(bool start) async {
    final now = DateTime.now();
    final initial = start ? from : to ?? from?.add(const Duration(hours: 1));
    final d = await showDatePicker(
      context: context,
      initialDate: initial != null && initial.isAfter(now) ? initial : now,
      firstDate: now,
      lastDate: DateTime(now.year + 100),
    );
    if (!mounted || d == null) return;
    final v = await showTimePicker(
      context: context,
      initialTime: TimeOfDay.fromDateTime(initial ?? now),
    );
    if (!mounted || v == null) return;
    final selected = DateTime(d.year, d.month, d.day, v.hour, v.minute);
    setState(() {
      if (start) {
        from = selected;
      } else {
        to = selected;
      }
    });
  }

  void send(VisitAction action, Map<String, dynamic> input) {
    if (!r.allows(action, input)) {
      setState(
        () => error = action == VisitAction.reschedule
            ? 'Choose a future start and an end up to four hours later.'
            : 'Check your entry and the current appointment status.',
      );
      return;
    }
    setState(() => error = null);
    access.clear();
    widget.send(action, input);
  }

  Widget text(TextEditingController c, String label, int max) => TextField(
    controller: c,
    maxLength: max,
    decoration: InputDecoration(labelText: label),
  );
  @override
  Widget build(BuildContext context) {
    final complete = r.moves.contains('COMPLETED');
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Text('${date(r.start)} – ${date(r.end)}'),
        Text('${displayWords(r.mode)} · Host · ${displayWords(r.host)}'),
        if (r.reference.isNotEmpty) SelectableText(r.reference),
        if (r.proposed != null && r.until != null)
          Text(
            'Awaiting customer response · ${date(r.proposed!)} – ${date(r.until!)}',
          ),
        if (r.reason.isNotEmpty) Text('Cancelled · ${displayWords(r.reason)}'),
        if (r.mode == 'VIRTUAL_LIVE')
          Text('CF Meet · ${displayWords(r.video)}'),
        SelectableText('Listing · ${r.listing}'),
        if (r.occupied)
          Text(
            r.consent
                ? 'Occupant consent recorded'
                : 'Occupied property · consent pending',
          ),
        TextButton(
          onPressed: widget.reload,
          child: const Text('Refresh viewing'),
        ),
        if (error != null) Semantics(liveRegion: true, child: Text(error!)),
        if (r.active && r.occupied && !r.consent) ...[
          text(consent, 'Occupant consent reference', 128),
          OutlinedButton(
            onPressed: () =>
                send(VisitAction.consent, {'consent_ref': consent.text.trim()}),
            child: const Text('Record consent'),
          ),
        ],
        if (r.status == 'REQUESTED' &&
            r.moves.contains('CONFIRMED') &&
            r.start.isAfter(DateTime.now()))
          FilledButton(
            onPressed: () => send(VisitAction.approve, {}),
            child: const Text('Approve viewing'),
          ),
        if (r.moves.contains('CHECKED_IN')) ...[
          if (r.issued)
            TextField(
              controller: access,
              maxLength: 6,
              obscureText: true,
              keyboardType: TextInputType.number,
              decoration: const InputDecoration(
                labelText: 'Visitor access code',
              ),
            ),
          FilledButton(
            onPressed: () => send(VisitAction.checkIn, {
              if (r.issued) 'access_code': access.text.trim(),
            }),
            child: const Text('Check in visitor'),
          ),
        ],
        if (complete ||
            r.moves.contains('NO_SHOW') &&
                !r.start.isAfter(DateTime.now())) ...[
          _Choice(
            label: 'Rating out of five',
            choices: const ['NO_RATING', '1', '2', '3', '4', '5'],
            value: rating,
            onChanged: (v) => setState(() => rating = v),
          ),
          text(feedback, 'Visit feedback', 2000),
          CheckboxListTile(
            value: safety,
            title: const Text('Flag a safety concern for review'),
            onChanged: (v) => setState(() => safety = v == true),
          ),
          FilledButton(
            onPressed: () => send(VisitAction.outcome, {
              'outcome': complete ? 'COMPLETED' : 'NO_SHOW',
              'safety_flag': safety,
              'rating': ?int.tryParse(rating),
              if (feedback.text.trim().isNotEmpty)
                'feedback': feedback.text.trim(),
            }),
            child: Text(complete ? 'Complete viewing' : 'Confirm no-show'),
          ),
        ],
        if (r.active)
          ExpansionTile(
            title: const Text('Assign a host'),
            children: [
              _Choice(
                label: 'Host type',
                choices: Viewing.hosts,
                value: host,
                onChanged: (v) => setState(() {
                  host = v;
                  hostId.clear();
                }),
              ),
              if (host != 'OWNER')
                text(
                  hostId,
                  host == 'MANAGER'
                      ? 'Manager assignment ID'
                      : 'Authorised representative ID',
                  36,
                ),
              OutlinedButton(
                onPressed: () => send(VisitAction.host, {
                  'host_type': host,
                  if (host != 'OWNER') 'host_ref_id': hostId.text.trim(),
                }),
                child: const Text('Save host'),
              ),
            ],
          ),
        if (r.moves.contains('RESCHEDULED'))
          ExpansionTile(
            title: const Text('Propose a new time'),
            children: [
              const Text(
                'Choose up to four hours in local time. The customer needs to accept the proposal.',
              ),
              for (final start in [true, false])
                ListTile(
                  title: Text(start ? 'Proposed start' : 'Proposed end'),
                  subtitle: Text(
                    (start ? from : to) == null
                        ? 'Choose date and time'
                        : date((start ? from : to)!),
                  ),
                  onTap: () => pick(start),
                ),
              OutlinedButton(
                onPressed: () => send(VisitAction.reschedule, {
                  'starts_at': from?.toUtc().toIso8601String(),
                  'ends_at': to?.toUtc().toIso8601String(),
                }),
                child: const Text('Send time proposal'),
              ),
            ],
          ),
        if (r.moves.contains('CANCELLED'))
          ExpansionTile(
            title: const Text('Cancel viewing'),
            children: [
              _Choice(
                label: 'Cancellation reason',
                choices: const ['CHOOSE_REASON', ...visitReasons],
                value: reason,
                onChanged: (v) => setState(() => reason = v),
              ),
              OutlinedButton(
                onPressed: visitReasons.contains(reason)
                    ? () => send(VisitAction.cancel, {'reason_code': reason})
                    : null,
                child: const Text('Confirm viewing cancellation'),
              ),
            ],
          ),
        const SizedBox(height: 14),
        text(notes, 'Owner notes', 2000),
        OutlinedButton(
          onPressed: () => send(VisitAction.notes, {'owner_notes': notes.text}),
          child: const Text('Save viewing notes'),
        ),
        if (r.attendance.isNotEmpty)
          Text('Visit history', style: Theme.of(context).textTheme.titleLarge),
        for (final a in r.attendance)
          ListTile(
            contentPadding: EdgeInsets.zero,
            title: Text(
              '${displayWords(a.party)} · ${displayWords(a.outcome)}',
            ),
            subtitle: Text(
              [
                date(a.at),
                if (a.feedback.isNotEmpty) a.feedback,
                if (a.rating != null) '${a.rating}/5',
                if (a.flag) 'Safety concern flagged',
              ].join(' · '),
            ),
          ),
      ],
    );
  }
}
