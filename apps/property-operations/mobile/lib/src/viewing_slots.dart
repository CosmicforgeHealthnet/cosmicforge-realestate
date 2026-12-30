part of 'owner_operations.dart';

class _ViewingSlots extends StatefulWidget {
  const _ViewingSlots({required this.controls, required this.close});
  final _ListingControls controls;
  final VoidCallback close;
  @override
  State<_ViewingSlots> createState() => _SlotState();
}

class _SlotState extends State<_ViewingSlots> {
  _ListingControls get c => widget.controls;
  final notes = TextEditingController(),
      capacity = TextEditingController(text: '1');
  DateTime? start, end;
  List<VisitWindow>? windows;
  String mode = visitTypes.first;
  String? message;
  String? last, token;
  int limit = 10;

  String key(Object input) {
    final fingerprint = jsonEncode(input);
    if (last != fingerprint) {
      last = fingerprint;
      token = c.api.newIntent();
    }
    return token!;
  }

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) load();
    });
  }

  @override
  void dispose() {
    capacity.dispose();
    notes.dispose();
    super.dispose();
  }

  Future<void> load() async {
    final data = await c.run((s) => c.api.viewingSlots(s, c.record));
    if (mounted && data != null) setState(() => windows = data);
  }

  String describe(DateTime moment) {
    final time = moment.toLocal();
    return '${MaterialLocalizations.of(context).formatMediumDate(time)} · ${TimeOfDay.fromDateTime(time).format(context)}';
  }

  Future<void> pick(bool from) async {
    final now = DateTime.now();
    final initial = from ? start : end ?? start?.add(const Duration(hours: 1));
    final date = await showDatePicker(
      context: context,
      initialDate: initial != null && initial.isAfter(now) ? initial : now,
      firstDate: now,
      lastDate: DateTime(now.year + 100),
    );
    if (!mounted || date == null) return;
    final clock = await showTimePicker(
      context: context,
      initialTime: TimeOfDay.fromDateTime(initial ?? now),
    );
    if (!mounted || clock == null) return;
    final time = DateTime(
      date.year,
      date.month,
      date.day,
      clock.hour,
      clock.minute,
    );
    setState(() {
      if (from) {
        start = time;
      } else {
        end = time;
      }
    });
  }

  Future<void> create() async {
    final from = start, to = end, count = int.tryParse(capacity.text);
    if (from == null ||
        to == null ||
        !from.isAfter(DateTime.now()) ||
        !to.isAfter(from) ||
        to.difference(from) > const Duration(hours: 8)) {
      setState(
        () => message =
            'Choose a future start and an end up to eight hours later.',
      );
      return;
    }
    if (count == null || count < 1 || count > 200) {
      setState(() => message = 'Enter a capacity of 1 to 200 people.');
      return;
    }
    final note = notes.text.trim(), type = mode;
    final id = key(VisitWindow.input(from, to, type, count, note));
    setState(() => message = null);
    final item = await c.run(
      (s) => c.api.scheduleVisit(s, c.record, from, to, type, count, note, id),
    );
    if (item == null || !mounted) return;
    setState(() {
      start = null;
      end = null;
      notes.clear();
      capacity.text = '1';
      last = null;
      message = 'Viewing slot opened.';
    });
    await load();
  }

  Future<void> cancel(VisitWindow item) async {
    var reason = 'CHOOSE_REASON';
    final choice = await showDialog<String>(
      context: context,
      builder: (dialog) => StatefulBuilder(
        builder: (context, change) => AlertDialog(
          title: const Text('Cancel this slot?'),
          scrollable: true,
          content: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(describe(item.start)),
              Text(
                'All bookings will also be cancelled. Currently booked · ${item.booked}',
              ),
              const SizedBox(height: 16),
              _Choice(
                label: 'Cancellation reason',
                choices: const ['CHOOSE_REASON', ...visitReasons],
                value: reason,
                onChanged: (value) => change(() => reason = value),
              ),
            ],
          ),
          actions: [
            TextButton(
              onPressed: () => Navigator.pop(dialog),
              child: const Text('Keep slot'),
            ),
            FilledButton(
              onPressed: visitReasons.contains(reason)
                  ? () => Navigator.pop(dialog, reason)
                  : null,
              child: const Text('Confirm cancellation'),
            ),
          ],
        ),
      ),
    );
    if (!mounted || choice == null) return;
    final id = key([item.id, choice]);
    setState(() => message = null);
    final result = await c.run(
      (s) => c.api.cancelSlot(s, c.record, item, choice, id),
    );
    if (!mounted || result == null) return;
    setState(() {
      last = null;
      windows = null;
      message = 'Slot and associated bookings cancelled.';
    });
    await load();
  }

  @override
  Widget build(BuildContext context) => Column(
    crossAxisAlignment: CrossAxisAlignment.stretch,
    children: [
      TextButton.icon(
        icon: const Icon(Icons.arrow_back),
        onPressed: widget.close,
        label: const Text('Listing details'),
      ),
      Text('Viewing slots', style: Theme.of(context).textTheme.headlineSmall),
      const Text(
        'Shown in your device time zone. Each slot can last up to eight hours.',
      ),
      OutlinedButton.icon(
        onPressed: load,
        icon: const Icon(Icons.refresh),
        label: const Text('Refresh slots'),
      ),
      if (message != null) Semantics(liveRegion: true, child: Text(message!)),
      if (windows?.isEmpty == true)
        const Text('No upcoming slots for this listing.'),
      for (final item in windows?.take(limit) ?? const <VisitWindow>[])
        Card(
          child: Padding(
            padding: const EdgeInsets.all(16),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  describe(item.start),
                  style: Theme.of(context).textTheme.titleMedium,
                ),
                Text('Until ${describe(item.end)}'),
                Text(
                  '${displayWords(item.mode)} · ${displayWords(item.host)} · ${displayWords(item.status)}',
                ),
                Text('${item.booked} of ${item.capacity} booked'),
                if (item.notes.isNotEmpty) Text(item.notes),
                if (item.status == 'OPEN')
                  TextButton(
                    onPressed: () => cancel(item),
                    child: const Text('Cancel slot'),
                  ),
              ],
            ),
          ),
        ),
      if ((windows?.length ?? 0) > limit)
        TextButton(
          onPressed: () => setState(() => limit += 10),
          child: const Text('Show more slots'),
        ),
      const Divider(height: 32),
      Text('New viewing slot', style: Theme.of(context).textTheme.titleLarge),
      for (final from in [true, false])
        ListTile(
          leading: const Icon(Icons.event_outlined),
          title: Text(from ? 'Slot start' : 'Slot end'),
          subtitle: Text(
            (from ? start : end) == null
                ? 'Choose date and time'
                : describe((from ? start : end)!),
          ),
          onTap: () => pick(from),
        ),
      const SizedBox(height: 14),
      _Choice(
        label: 'Viewing format',
        choices: visitTypes,
        value: mode,
        onChanged: (v) => setState(() => mode = v),
      ),
      TextField(
        controller: capacity,
        keyboardType: TextInputType.number,
        decoration: const InputDecoration(labelText: 'Capacity'),
      ),
      const SizedBox(height: 14),
      TextField(
        controller: notes,
        maxLength: 1000,
        decoration: const InputDecoration(labelText: 'Slot notes'),
      ),
      FilledButton(onPressed: create, child: const Text('Open viewing slot')),
    ],
  );
}
