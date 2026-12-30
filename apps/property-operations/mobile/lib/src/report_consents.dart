part of 'professional_services.dart';

class _ReportConsents extends StatefulWidget {
  const _ReportConsents({required this.area, required this.back});
  final ProfessionalServices area;
  final VoidCallback back;
  @override
  State<_ReportConsents> createState() => _ReportConsentsState();
}

class _ReportConsentsState extends State<_ReportConsents> {
  ProfessionalServices get area => widget.area;
  bool get active => mounted && area.session.current == area.workspace;
  bool busy = false, confirmed = false, allow = false;
  ConsentPage? page;
  InboxRow? selected;
  String? cursor, error, note, intent;
  final previous = <String?>[];
  final scroll = ScrollController();
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (active) load(null);
    });
  }

  @override
  void dispose() {
    scroll.dispose();
    super.dispose();
  }

  void top() {
    if (scroll.hasClients) scroll.jumpTo(0);
  }

  Future<void> load(String? after, {bool submit = false}) async {
    if (!active || busy || submit && (!confirmed || selected == null)) return;
    setState(() {
      busy = true;
      note = error = null;
    });
    try {
      await area.session.waitUntilIdle();
      if (!active) return;
      final w = area.workspace;
      final member = w.kind == WorkspaceKind.business
          ? await area.session.canonicalRequest(
              (s) => area.api.myAuthority(s, w),
            )
          : null;
      if (!active) return;
      final a = InboxAccess(w, member);
      if (submit) {
        final r = await area.session.scopedRequest(
          w,
          (s) => area.api.decideConsent(s, a, selected!, allow, intent!),
          write: true,
        );
        if (!active) return;
        if (r == null) throw area.session.problem ?? Problem.denied;
        note = allow
            ? 'Consent recorded. The property holder still needs to decide.'
            : 'Report · ${displayWords(r["state"])}';
        selected = null;
        confirmed = false;
        intent = null;
      }
      page = null;
      cursor = after;
      final next = await area.session.scopedRequest(
        w,
        (s) => area.api.reportConsents(s, a, cursor),
      );
      if (!active) return;
      if (next == null) throw area.session.problem ?? Problem.denied;
      page = next;
    } catch (e) {
      if (!active) return;
      if (e == Problem.denied || e == Problem.revoked) {
        page = null;
        selected = null;
      }
      error = e is Problem
          ? e.message
          : 'Unable to check consent. Refresh to confirm the latest state.';
    } finally {
      if (active) {
        setState(() => busy = false);
        top();
      }
    }
  }

  void choose(InboxRow row, bool agree) {
    setState(() {
      confirmed = false;
      selected = row;
      allow = agree;
      intent = area.api.newRequestReference();
      error = note = null;
    });
    top();
  }

  Widget action(String label, VoidCallback f) =>
      OutlinedButton(onPressed: busy ? null : f, child: Text(label));
  @override
  Widget build(BuildContext context) {
    final item = selected;
    return ListView(
      controller: scroll,
      padding: const EdgeInsets.all(20),
      children: [
        Text(
          'Report consent',
          style: Theme.of(context).textTheme.headlineSmall,
        ),
        Text(
          '${area.workspace.title} · Decide which reports you commissioned may be offered for a property passport. The property holder chooses whether to accept them.',
        ),
        if (busy) const LinearProgressIndicator(),
        if (error != null)
          Semantics(
            liveRegion: true,
            child: Text(
              error!,
              style: TextStyle(color: Theme.of(context).colorScheme.error),
            ),
          ),
        if (note != null) Semantics(liveRegion: true, child: Text(note!)),
        if (item != null) ...[
          Text(item['title'], style: Theme.of(context).textTheme.titleLarge),
          Text('Property · ${item["property_ref"]}'),
          Text(
            allow
                ? 'Allow the holder to consider this report with up to ${displayWords(item["visibility"])} visibility?'
                : item['state'] == 'ACCEPTED'
                ? 'Withdraw consent and remove this report from the passport?'
                : 'Refuse this offer and close the proposal?',
          ),
          CheckboxListTile(
            value: confirmed,
            title: const Text('I have checked the report and its audience.'),
            onChanged: busy ? null : (v) => setState(() => confirmed = v!),
          ),
          FilledButton(
            onPressed: busy || !confirmed
                ? null
                : () => load(cursor, submit: true),
            child: const Text('Confirm decision'),
          ),
          action('Cancel', () {
            setState(() => selected = null);
            load(cursor);
          }),
        ] else ...[
          action('Back to professionals', widget.back),
          action('Refresh consent', () => load(cursor)),
          if (page != null && !busy) ...[
            if (page!.items.isEmpty)
              const Text('No reports have been proposed.'),
            for (final r in page!.items) ...[
              const Divider(),
              Text(
                '${r["title"]} · ${displayWords(r["state"])}',
                style: Theme.of(context).textTheme.titleMedium,
              ),
              SelectableText('Property · ${r["property_ref"]}'),
              Text(
                '${displayWords(r["kind"])} · ${displayWords(r["standing"])} · ${displayWords(r["visibility"])} visibility',
              ),
              Text(r['public_summary'] ?? ''),
              if ((r['end_reason'] ?? '') != '') Text(r['end_reason']),
              if (r['state'] == 'PROPOSED' && r['consented_at'] != null)
                const Text('Consent recorded · Awaiting holder decision'),
              if (page!.write && r['state'] == 'PROPOSED') ...[
                if (r['consented_at'] == null)
                  action('Allow proposal', () => choose(r, true)),
                action('Refuse proposal', () => choose(r, false)),
              ],
              if (page!.write && r['state'] == 'ACCEPTED')
                action('Withdraw consent', () => choose(r, false)),
            ],
            if (page!.cursor != null)
              action('More reports', () {
                previous.add(cursor);
                load(page!.cursor);
              }),
          ],
          if (previous.isNotEmpty)
            action('Previous reports', () => load(previous.removeLast())),
        ],
      ].map<Widget>((child) => Padding(padding: const EdgeInsets.only(bottom: 10), child: child)).toList(),
    );
  }
}
