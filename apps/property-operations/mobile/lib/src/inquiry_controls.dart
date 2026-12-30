part of 'owner_operations.dart';

class _InquiryControls extends StatefulWidget {
  const _InquiryControls({
    super.key,
    required this.lead,
    required this.send,
    required this.reload,
  });
  final Inquiry lead;
  final Future<void> Function(LeadAction, Map<String, dynamic>) send;
  final VoidCallback reload;
  @override
  State<_InquiryControls> createState() => _InquiryState();
}

class _InquiryState extends State<_InquiryControls> {
  Inquiry get lead => widget.lead;
  late String priority = lead.priority,
      budget = flag(lead.within),
      pets = flag(lead.pets);
  late String? move = lead.moveIn;
  final note = TextEditingController(), reason = TextEditingController();
  late final people = TextEditingController(
        text: lead.people?.toString() ?? '',
      ),
      months = TextEditingController(text: lead.months?.toString() ?? '');
  String lost = 'CHOOSE_REASON', outcome = 'CHOOSE_OUTCOME';
  DateTime? reminder;
  String? error;
  String flag(bool? v) => v == null
      ? 'UNKNOWN'
      : v
      ? 'YES'
      : 'NO';
  String local(DateTime t) =>
      '${MaterialLocalizations.of(context).formatMediumDate(t)} · ${TimeOfDay.fromDateTime(t).format(context)}';
  @override
  void dispose() {
    for (final field in [note, reason, people, months]) {
      field.dispose();
    }
    super.dispose();
  }

  Future<void> date(bool time) async {
    final initial = time ? reminder : DateTime.tryParse(move ?? '');
    final year = DateTime.now().year;
    final day = await showDatePicker(
      context: context,
      initialDate: initial ?? DateTime.now(),
      firstDate: DateTime(year - 100),
      lastDate: DateTime(year + 150),
    );
    if (!mounted || day == null) return;
    if (!time) {
      setState(() => move = day.toIso8601String().split('T').first);
      return;
    }
    final hour = await showTimePicker(
      context: context,
      initialTime: initial == null
          ? TimeOfDay.now()
          : TimeOfDay.fromDateTime(initial),
    );
    if (mounted && hour != null) {
      setState(
        () => reminder = DateTime(
          day.year,
          day.month,
          day.day,
          hour.hour,
          hour.minute,
        ),
      );
    }
  }

  Future<void> submit(LeadAction action, Map<String, dynamic> input) async {
    setState(() => error = null);
    await widget.send(action, input);
  }

  void qualify() {
    final count = int.tryParse(people.text), term = int.tryParse(months.text);
    if (people.text.isNotEmpty && (count == null || count < 1 || count > 100) ||
        months.text.isNotEmpty && (term == null || term < 1 || term > 600)) {
      setState(
        () => error =
            'Enter 1 to 100 occupants and a term from 1 to 600 months, or leave these fields empty.',
      );
      return;
    }
    submit(LeadAction.qualify, {
      'outcome': 'QUALIFIED',
      'intended_move_in': ?move,
      'occupants': ?count,
      'term_months': ?term,
      if (budget != 'UNKNOWN') 'budget_within_range': budget == 'YES',
      if (pets != 'UNKNOWN') 'has_pets': pets == 'YES',
    });
  }

  Widget number(String label, TextEditingController c) => Padding(
    padding: const EdgeInsets.only(bottom: 12),
    child: TextField(
      controller: c,
      decoration: InputDecoration(labelText: label),
      keyboardType: TextInputType.number,
    ),
  );
  @override
  Widget build(BuildContext context) {
    final options = lead.stages
        .where((s) => s == 'CLOSED_WON' || s == 'CLOSED_LOST')
        .toList();
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Text('${displayWords(lead.channel)} · ${local(lead.created)}'),
        SelectableText('Listing · ${lead.listing}'),
        if (lead.follow != null) Text('Follow up · ${local(lead.follow!)}'),
        if (lead.reason.isNotEmpty)
          Text('Closed · ${displayWords(lead.reason)}'),
        if (lead.moveIn != null) Text('Intended move-in · ${lead.moveIn}'),
        if (lead.people != null) Text('Occupants · ${lead.people}'),
        if (lead.months != null) Text('Term · ${lead.months} months'),
        if (lead.within != null)
          Text('Budget within range · ${displayWords(flag(lead.within))}'),
        if (lead.pets != null)
          Text('Has pets · ${displayWords(flag(lead.pets))}'),
        TextButton(
          onPressed: widget.reload,
          child: const Text('Refresh enquiry'),
        ),
        if (lead.stages.contains('ACKNOWLEDGED'))
          FilledButton(
            onPressed: () => submit(LeadAction.acknowledge, {}),
            child: const Text('Acknowledge enquiry'),
          ),
        ExpansionTile(
          title: const Text('Follow-up'),
          maintainState: true,
          children: [
            _Choice(
              label: 'Priority',
              choices: leadPriorities,
              value: priority,
              onChanged: (v) => setState(() => priority = v),
            ),
            ListTile(
              title: const Text('Next reminder in local time'),
              subtitle: Text(
                reminder == null ? 'Keep current reminder' : local(reminder!),
              ),
              onTap: () => date(true),
            ),
            TextField(
              controller: note,
              maxLength: 2000,
              maxLines: 3,
              decoration: const InputDecoration(
                labelText: 'Private note',
                helperText: 'This note stays out of customer messages.',
              ),
            ),
            OutlinedButton(
              onPressed: () => submit(LeadAction.note, {
                'priority': priority,
                'follow_up_at': ?reminder?.toUtc().toIso8601String(),
                if (note.text.trim().isNotEmpty) 'note': note.text.trim(),
              }),
              child: const Text('Save follow-up'),
            ),
          ],
        ),
        if (lead.stages.contains('QUALIFIED'))
          ExpansionTile(
            maintainState: true,
            title: const Text('Qualification'),
            children: [
              const Text('Only record details the customer has confirmed.'),
              ListTile(
                title: const Text('Intended move-in'),
                subtitle: Text(move ?? 'Choose date'),
                onTap: () => date(false),
              ),
              number('Occupants', people),
              number('Term in months', months),
              _Choice(
                label: 'Budget within range',
                choices: const ['UNKNOWN', 'YES', 'NO'],
                value: budget,
                onChanged: (v) => setState(() => budget = v),
              ),
              _Choice(
                label: 'Has pets',
                choices: const ['UNKNOWN', 'YES', 'NO'],
                value: pets,
                onChanged: (v) => setState(() => pets = v),
              ),
              if (error != null)
                Semantics(liveRegion: true, child: Text(error!)),
              FilledButton(
                onPressed: qualify,
                child: const Text('Mark as qualified'),
              ),
            ],
          ),
        if (options.isNotEmpty)
          ExpansionTile(
            title: const Text('Close enquiry'),
            children: [
              _Choice(
                label: 'Outcome',
                choices: ['CHOOSE_OUTCOME', ...options],
                value: outcome,
                onChanged: (v) => setState(() => outcome = v),
              ),
              if (outcome == 'CLOSED_LOST')
                _Choice(
                  label: 'Reason',
                  choices: ['CHOOSE_REASON', ...lostReasons],
                  value: lost,
                  onChanged: (v) => setState(() => lost = v),
                ),
              if (outcome == 'CLOSED_WON')
                TextField(
                  controller: reason,
                  onChanged: (_) => setState(() {}),
                  textCapitalization: TextCapitalization.characters,
                  maxLength: 64,
                  decoration: const InputDecoration(
                    labelText: 'Outcome reason code',
                    helperText: 'Uppercase letters, digits and underscores',
                  ),
                ),
              const Text(
                'Closing ends this enquiry. No agreement or payment is created.',
              ),
              FilledButton(
                onPressed:
                    lead.allows(LeadAction.close, {
                      'outcome': outcome,
                      'reason_code': outcome == 'CLOSED_WON'
                          ? reason.text
                          : lost,
                    })
                    ? () => submit(LeadAction.close, {
                        'outcome': outcome,
                        'reason_code': outcome == 'CLOSED_WON'
                            ? reason.text
                            : lost,
                      })
                    : null,
                child: const Text('Confirm closure'),
              ),
            ],
          ),
        const SizedBox(height: 16),
        Text('Activity', style: Theme.of(context).textTheme.titleLarge),
        if (lead.activities.isEmpty) const Text('No activity recorded.'),
        for (final a in lead.activities)
          ListTile(
            contentPadding: EdgeInsets.zero,
            title: Text('${displayWords(a.kind)} · ${local(a.at)}'),
            subtitle: a.note.isEmpty ? null : Text(a.note),
          ),
      ],
    );
  }
}
