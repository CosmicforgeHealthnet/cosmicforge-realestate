part of 'customer_inbox.dart';

class _GuestDesk extends StatefulWidget {
  const _GuestDesk(this.host, this.place);
  final _InboxState host;
  final InboxProperty place;
  @override
  State<_GuestDesk> createState() => _GuestDeskState();
}

class _GuestDeskState extends State<_GuestDesk> {
  Gateway get api => widget.host.api;
  Workspace get w => widget.host.widget.workspace;
  SessionController get session => widget.host.widget.session;
  bool get active => mounted && widget.host.active;
  final answer = TextEditingController(), outcome = TextEditingController();
  final scroll = ScrollController();
  String? choice, intent, error;
  bool busy = false, write = false, all = false, checked = false;
  int offset = 0;
  List<StayDeskTicket>? queue;
  StayDeskTicket? selected, saved;
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (active) load();
    });
  }

  @override
  void dispose() {
    scroll.dispose();
    answer.dispose();
    outcome.dispose();
    super.dispose();
  }

  void clear() {
    answer.clear();
    outcome.clear();
    checked = false;
    selected = saved = null;
    choice = intent = null;
  }

  void changed() {
    setState(() {
      checked = false;
      intent = null;
    });
  }

  void top() {
    if (scroll.hasClients) scroll.jumpTo(0);
  }

  Future<void> run(bool send) async {
    if (!active || busy) return;
    setState(() {
      busy = true;
      queue = null;
      error = null;
      if (!send) clear();
    });
    try {
      await session.waitUntilIdle();
      if (!active) return;
      final member = await session.canonicalRequest(
        (s) => api.myAuthority(s, w),
      );
      if (!active) return;
      final access = InboxAccess(w, member);
      write = access.permits('pms:write', widget.place.source);
      if (!access.permits('pms:read', widget.place.source) || send && !write) {
        throw Problem.denied;
      }
      if (send) {
        intent ??= api.newIntent();
        final receipt = await session.scopedRequest(
          w,
          (s) => api.answerGuest(
            s,
            access,
            widget.place,
            selected!,
            all: all,
            offset: offset,
            state: choice!,
            answer: answer.text.trim(),
            outcome: outcome.text.trim(),
            intent: intent!,
          ),
          write: true,
        );
        if (!active) return;
        if (receipt == null) throw session.problem ?? Problem.unavailable;
        clear();
        saved = receipt;
      } else {
        queue = await session.scopedRequest(
          w,
          (s) => api.deskRequests(
            s,
            access,
            widget.place,
            all: all,
            offset: offset,
          ),
        );
        if (queue == null) throw session.problem ?? Problem.unavailable;
      }
    } catch (e) {
      if (!active) return;
      if (e == Problem.denied ||
          e == Problem.expired ||
          e == Problem.revoked ||
          e == Problem.conflict) {
        clear();
      }
      error = e is Problem
          ? e.message
          : 'Unable to check this request. Reload the queue.';
    } finally {
      if (active) {
        setState(() => busy = false);
        top();
      }
    }
  }

  Future<void> load() => run(false);
  Widget details(StayDeskTicket r) => Column(
    crossAxisAlignment: CrossAxisAlignment.stretch,
    children: [
      Text(
        '${displayWords(r.kind)} · ${displayWords(r.state)}',
        style: Theme.of(context).textTheme.titleMedium,
      ),
      if (r.kind == 'EMERGENCY')
        Text(
          'Follow the property’s emergency procedure immediately.',
          style: TextStyle(color: Theme.of(context).colorScheme.error),
        ),
      Text(r.statement),
      if (r.notes.isNotEmpty) Text(r.notes.join(' · ')),
      Text(_when(r.created)),
      SelectableText('Reservation · ${r.reservation}'),
      if (r.answer.isNotEmpty) Text('Last answer · ${r.answer}'),
      if (r.outcome.isNotEmpty) Text('Outcome · ${r.outcome}'),
      if (r.task != null) SelectableText('House task · ${r.task}'),
    ],
  );
  @override
  Widget build(BuildContext context) {
    final valid =
        choice != null &&
        (choice == 'ACKNOWLEDGED' || answer.text.trim().length >= 3) &&
        utf8.encode(answer.text.trim()).length <= 2000 &&
        utf8.encode(outcome.text.trim()).length <= 300;
    return ListView(
      controller: scroll,
      padding: const EdgeInsets.all(20),
      children: [
        TextButton.icon(
          icon: const Icon(Icons.arrow_back),
          onPressed: busy ? null : widget.host.closeRecords,
          label: const Text('Back to properties'),
        ),
        Text(w.title),
        Text(
          widget.place.label,
          style: Theme.of(context).textTheme.headlineSmall,
        ),
        Text('Guest requests', style: Theme.of(context).textTheme.titleLarge),
        if (busy) const LinearProgressIndicator(),
        if (error != null)
          Semantics(
            liveRegion: true,
            child: Text(
              error!,
              style: TextStyle(color: Theme.of(context).colorScheme.error),
            ),
          ),
        if (saved case final receipt?) ...[
          const Text('Guest response recorded'),
          details(receipt),
          OutlinedButton(
            onPressed: busy ? null : load,
            child: const Text('Return to queue'),
          ),
        ] else if (selected case final item?) ...[
          details(item),
          const SizedBox(height: 12),
          DropdownButtonFormField<String>(
            decoration: const InputDecoration(labelText: 'Response'),
            items: [
              for (final v in item.choices)
                DropdownMenuItem(value: v, child: Text(displayWords(v))),
            ],
            onChanged: busy
                ? null
                : (v) {
                    choice = v;
                    changed();
                  },
          ),
          TextField(
            enabled: !busy,
            controller: answer,
            onChanged: (_) => changed(),
            maxLength: 2000,
            minLines: 2,
            maxLines: 6,
            decoration: const InputDecoration(labelText: 'Message to guest'),
          ),
          TextField(
            enabled: !busy,
            controller: outcome,
            onChanged: (_) => changed(),
            maxLength: 300,
            decoration: const InputDecoration(
              labelText: 'Outcome reference (optional)',
            ),
          ),
          const Text(
            'Update the booking separately before confirming changes. Accepting a room service request can create a task for staff.',
          ),
          if (!valid && choice != null)
            const Text(
              'Use at least three characters for a final answer. The message and reference limits are 2,000 and 300 bytes.',
            ),
          CheckboxListTile(
            value: checked,
            onChanged: busy || !valid
                ? null
                : (v) => setState(() => checked = v == true),
            title: const Text('I checked the reservation and guest response.'),
          ),
          FilledButton(
            onPressed: !valid || !checked || busy ? null : () => run(true),
            child: const Text('Send response'),
          ),
          TextButton(
            onPressed: busy ? null : load,
            child: const Text('Reload queue'),
          ),
        ] else ...[
          Wrap(
            spacing: 8,
            children: [
              for (final mode in [false, true])
                ChoiceChip(
                  label: Text(mode ? 'All requests' : 'Waiting'),
                  selected: all == mode,
                  onSelected: busy
                      ? null
                      : (_) {
                          offset = 0;
                          all = mode;
                          load();
                        },
                ),
            ],
          ),
          OutlinedButton(
            onPressed: busy ? null : load,
            child: const Text('Refresh requests'),
          ),
          if (queue?.isEmpty == true)
            const Text('No guest requests on this page.'),
          for (final item in queue ?? <StayDeskTicket>[]) ...[
            const Divider(),
            details(item),
            if (write && item.choices.isNotEmpty)
              FilledButton.tonal(
                onPressed: busy
                    ? null
                    : () {
                        setState(() => selected = item);
                        top();
                      },
                child: Text('Respond to ${displayWords(item.kind)}'),
              ),
          ],
          if (queue != null)
            Wrap(
              children: [
                TextButton(
                  onPressed: offset == 0 || busy
                      ? null
                      : () {
                          offset -= 20;
                          load();
                        },
                  child: const Text('Previous requests'),
                ),
                TextButton(
                  onPressed: offset >= 100000 || busy || queue!.length < 20
                      ? null
                      : () {
                          offset += 20;
                          load();
                        },
                  child: const Text('Next requests'),
                ),
              ],
            ),
        ],
      ],
    );
  }
}
