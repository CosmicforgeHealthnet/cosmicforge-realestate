part of 'main.dart';

const _apps = {
  'property-operations': 'Property Operations',
  'marketplace': 'Marketplace',
  'professional-services': 'Professional Services',
  'artisan': 'Artisan',
};
const _scopeNames = {
  'profile.basic': 'Basic profile',
  'identity.status': 'Verification status',
  'properties.read': 'Read property details',
  'acquisitions.read': 'Read acquisitions',
  'records.read': 'Read property records',
  'projects.read': 'Read projects',
  'engagements.read': 'Read professional engagements',
};
String _sharing(List<String>? items) =>
    items?.map((e) => _scopeNames[e] ?? e).join(' · ') ?? '';

class Connections extends StatefulWidget {
  const Connections(this.g, {super.key});
  final Gateway g;
  @override
  State<Connections> createState() => _ConnectionsState();
}

class _ConnectionsState extends State<Connections> {
  final pages = <String>[];
  int revision = 0;
  int tab = 0;
  ManagerClient get sdk => widget.g.sdk;
  void refresh() => setState(() {
    revision++;
    pages.clear();
  });
  Widget list(List<Widget> children, String? last) => Column(
    children: [
      if (children.isEmpty) const Text('No entries yet.'),
      ...children,
      Wrap(
        children: [
          if (pages.isNotEmpty)
            TextButton(
              onPressed: () => setState(() => pages.removeLast()),
              child: const Text('Newer'),
            ),
          if (children.length == 10 && last != null)
            TextButton(
              onPressed: () => setState(() => pages.add(last)),
              child: const Text('Older'),
            ),
        ],
      ),
    ],
  );
  Widget requests(P277Result data) => list([
    for (final r in data.items)
      Card(
        key: ValueKey(r.id),
        child: Padding(
          padding: const EdgeInsets.all(14),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(
                '${title(r.direction)} · ${_apps[r.product] ?? r.product}',
                style: Theme.of(context).textTheme.titleMedium,
              ),
              if (r.ownesto_id != null)
                Text('${r.masked_name ?? ''} · ${r.ownesto_id}'),
              Text(r.purpose),
              Text(_sharing(r.scopes)),
              Text(title(r.state)),
              if (r.state == 'PENDING') ...[
                Text('Expires ${when(r.expires_at)}'),
                if (r.direction == 'INCOMING') ...[
                  if (r.consent_hash.isNotEmpty &&
                      (r.scopes?.isNotEmpty ?? false))
                    NativeDecision('Approve sharing', (key) async {
                      await sdk.p281(
                        key: key,
                        path: P281Path({'id': r.id}),
                        body: P281Body({
                          'version': r.version,
                          'consent_hash': r.consent_hash,
                        }),
                      );
                    }, refresh),
                  NativeDecision('Decline request', (key) async {
                    await sdk.p283(
                      key: key,
                      path: P283Path({'id': r.id}),
                      body: P283Body({'version': r.version}),
                    );
                  }, refresh),
                  NativeDecision('Report and block', (key) async {
                    await sdk.p284(
                      key: key,
                      path: P284Path({'id': r.id}),
                      body: P284Body({
                        'version': r.version,
                        'reason': 'NOT_ME',
                      }),
                    );
                  }, refresh),
                ] else if (r.direction == 'OUTGOING')
                  NativeDecision('Cancel request', (key) async {
                    await sdk.p282(
                      key: key,
                      path: P282Path({'id': r.id}),
                      body: P282Body({'version': r.version}),
                    );
                  }, refresh),
              ],
            ],
          ),
        ),
      ),
  ], data.items.lastOrNull?.id);
  Widget linked(P271Result data) => list([
    for (final r in data.items)
      Card(
        key: ValueKey(r.id),
        child: Padding(
          padding: const EdgeInsets.all(14),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text('${_apps[r.product] ?? r.product} · ${r.ownesto_id}'),
              Text(r.masked_name),
              Text('${title(r.state)} · ${title(r.sharing)}'),
              Text(_sharing(r.scopes)),
              if (r.can_restore)
                NativeDecision('Restore sharing', (key) async {
                  await sdk.p275(
                    key: key,
                    path: P275Path({'id': r.id}),
                    body: P275Body({'version': r.version}),
                  );
                }, refresh),
              if (r.state == 'ACTIVE')
                NativeDecision('Report unknown link', (key) async {
                  await sdk.p274(
                    key: key,
                    path: P274Path({'id': r.id}),
                    body: P274Body({'version': r.version, 'reason': 'NOT_ME'}),
                  );
                }, refresh),
              if (r.state != 'REVOKED')
                NativeDecision('End sharing', (key) async {
                  await sdk.p276(
                    key: key,
                    path: P276Path({'id': r.id}),
                    body: P276Body({
                      'version': r.version,
                      'reason': 'NOT_NEEDED',
                    }),
                  );
                }, refresh),
            ],
          ),
        ),
      ),
  ], data.items.lastOrNull?.id);
  @override
  Widget build(BuildContext context) {
    final q = {'limit': 10, 'before': ?pages.lastOrNull};
    return ExpansionTile(
      title: const Text('Ownesto ID & linked accounts'),
      leading: const Icon(Icons.link),
      children: [
        Load(
          () => sdk.p285(),
          (id) => Column(
            children: [
              SelectableText(
                id.ownesto_id.isEmpty ? title(id.status) : id.ownesto_id,
                style: Theme.of(context).textTheme.headlineSmall,
              ),
              const Text(
                'Your permanent ID identifies you. Keep security codes private. Linking grants no management, company or payment authority.',
              ),
              _ConfirmIdentity(sdk),
              if (id.can_link) _AskToLink(sdk, refresh),
            ],
          ),
        ),
        Wrap(
          children: [
            for (final (i, name) in [
              'Requests',
              'Linked accounts',
              'Alerts',
              'History',
            ].indexed)
              ChoiceChip(
                label: Text(name),
                selected: tab == i,
                onSelected: (_) => setState(() {
                  tab = i;
                  pages.clear();
                }),
              ),
            IconButton(
              tooltip: 'Refresh connections',
              onPressed: refresh,
              icon: const Icon(Icons.refresh),
            ),
          ],
        ),
        KeyedSubtree(
          key: ValueKey('$revision.$tab.${pages.lastOrNull}'),
          child: switch (tab) {
            0 => Load(() => sdk.p277(query: P277Query(q)), requests),
            1 => Load(
              () => sdk.p271(query: P271Query({...q, 'ended': 'true'})),
              linked,
            ),
            2 => Load(
              () => sdk.p273(query: P273Query(q)),
              (d) => list([
                for (final r in d.items)
                  ListTile(
                    title: Text(r.message),
                    subtitle: Text(when(r.occurred_at)),
                  ),
              ], d.items.lastOrNull?.id),
            ),
            _ => Load(
              () => sdk.p272(query: P272Query(q)),
              (d) => list([
                for (final r in d.items)
                  ListTile(
                    title: Text(
                      '${title(r.action)} · ${_apps[r.product] ?? r.product}',
                    ),
                    subtitle: Text(
                      '${when(r.occurred_at)} · ${_sharing(r.scopes)}',
                    ),
                  ),
              ], d.items.lastOrNull?.id),
            ),
          },
        ),
      ],
    );
  }
}

class _ConfirmIdentity extends StatefulWidget {
  const _ConfirmIdentity(this.sdk);
  final ManagerClient sdk;
  @override
  State<_ConfirmIdentity> createState() => _ConfirmState();
}

class _ConfirmState extends State<_ConfirmIdentity> {
  P040Result? challenge;
  String code = '', status = '';
  @override
  Widget build(BuildContext context) => ExpansionTile(
    title: const Text('Confirm your identity'),
    children: [
      if (status.isNotEmpty) Text(status),
      NativeDecision('Request security code', (key) async {
        challenge = await widget.sdk.p040();
        code = '';
        status = '';
      }, () => setState(() {})),
      if (challenge != null) ...[
        TextField(
          key: ValueKey(challenge!.challenge_id),
          autofillHints: const [AutofillHints.oneTimeCode],
          maxLength: 6,
          keyboardType: TextInputType.number,
          decoration: InputDecoration(
            labelText: 'Code sent to ${challenge!.destination_hint}',
          ),
          onChanged: (v) => code = v,
        ),
        NativeDecision('Verify code', (key) async {
          final r = await widget.sdk.p041(
            body: P041Body({
              'challenge_id': challenge!.challenge_id,
              'code': code,
            }),
          );
          challenge = null;
          code = '';
          status = 'Confirmed until ${when(r.step_up_expires_at)}';
        }, () => setState(() {})),
      ],
    ],
  );
}

class _AskToLink extends StatefulWidget {
  const _AskToLink(this.sdk, this.refresh);
  final ManagerClient sdk;
  final VoidCallback refresh;
  @override
  State<_AskToLink> createState() => _AskState();
}

class _AskState extends State<_AskToLink> {
  String product = 'property-operations',
      field = 'ownesto_id',
      code = '',
      status = '';
  final address = TextEditingController(), purpose = TextEditingController();
  final scopes = <String>{};
  P279Result? challenge;
  P280Result? proof;
  int revision = 0;
  bool sending = false;
  void reset() {
    code = '';
    address.clear();
    purpose.clear();
    scopes.clear();
    challenge = null;
    proof = null;
    revision++;
    status = '';
  }

  @override
  void dispose() {
    address.dispose();
    purpose.dispose();
    super.dispose();
  }

  Future<void> send(String key) async {
    if (scopes.isEmpty ||
        purpose.text.trim().length < 3 ||
        address.text.trim().isEmpty) {
      setState(
        () =>
            status = 'Enter the account, a reason and at least one permission.',
      );
      throw const GatewayError(400, 'INVALID_REQUEST');
    }
    setState(() => sending = true);
    try {
      final r = await widget.sdk.p278(
        key: key,
        body: P278Body({
          'target_product': product,
          'scopes': scopes.toList(),
          'purpose': purpose.text.trim(),
          field: field == 'ownesto_id'
              ? address.text.trim().toUpperCase()
              : address.text.trim(),
          if (proof != null)
            'contact_challenge_id': proof!.contact_challenge_id,
        }),
      );
      if (!mounted) return;
      reset();
      status =
          'Request recorded. Check your other account before ${when(r.expires_at)}.';
    } finally {
      if (mounted) setState(() => sending = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final other = field != 'ownesto_id';
    return ExpansionTile(
      title: const Text('Link another account'),
      children: [
        const Text(
          'Choose what to share. Approve the request in your other app within ten minutes.',
        ),
        DropdownButtonFormField<String>(
          initialValue: product,
          isExpanded: true,
          decoration: const InputDecoration(labelText: 'Other app'),
          items: [
            for (final e in _apps.entries)
              DropdownMenuItem(value: e.key, child: Text(e.value)),
          ],
          onChanged: sending
              ? null
              : (v) => setState(() {
                  reset();
                  product = v!;
                }),
        ),
        DropdownButtonFormField<String>(
          initialValue: field,
          isExpanded: true,
          decoration: const InputDecoration(labelText: 'Find by'),
          items: [
            for (final e in {
              'ownesto_id': 'Ownesto ID',
              'email': 'Verified email',
              'phone': 'Verified phone',
            }.entries)
              DropdownMenuItem(value: e.key, child: Text(e.value)),
          ],
          onChanged: sending
              ? null
              : (v) => setState(() {
                  reset();
                  field = v!;
                }),
        ),
        TextField(
          controller: address,
          enabled: !sending && challenge == null,
          maxLength: other ? 254 : 10,
          autocorrect: false,
          enableSuggestions: false,
          keyboardType: field == 'email'
              ? TextInputType.emailAddress
              : field == 'phone'
              ? TextInputType.phone
              : TextInputType.text,
          decoration: InputDecoration(
            labelText: other ? title(field) : 'Other Ownesto ID',
          ),
          onChanged: (_) => setState(() => revision++),
        ),
        if (other && challenge == null)
          NativeDecision('Send contact code', (key) async {
            final gen = revision;
            final c = await widget.sdk.p279(
              body: P279Body({field: address.text.trim()}),
            );
            if (gen == revision) challenge = c;
          }, () => setState(() {})),
        if (challenge != null && proof == null) ...[
          TextField(
            maxLength: 6,
            keyboardType: TextInputType.number,
            autofillHints: const [AutofillHints.oneTimeCode],
            decoration: const InputDecoration(labelText: 'Contact code'),
            onChanged: (v) => code = v,
          ),
          NativeDecision('Verify contact', (key) async {
            final gen = revision;
            final result = await widget.sdk.p280(
              body: P280Body({
                'challenge_id': challenge!.challenge_id,
                'code': code,
              }),
            );
            if (gen == revision) {
              proof = result;
              code = '';
            }
          }, () => setState(() {})),
        ],
        if (challenge != null)
          TextButton(
            onPressed: sending ? null : () => setState(reset),
            child: const Text('Use another contact code'),
          ),
        if (!other || proof != null) ...[
          TextField(
            controller: purpose,
            enabled: !sending,
            decoration: const InputDecoration(labelText: 'Reason for sharing'),
            maxLength: 200,
            onChanged: (_) => setState(() => revision++),
          ),
          for (final id in [
            'profile.basic',
            'identity.status',
            'properties.read',
            if (product == 'marketplace') 'acquisitions.read',
            if (['marketplace', 'property-operations'].contains(product)) ...[
              'records.read',
              'projects.read',
            ] else
              'engagements.read',
          ])
            CheckboxListTile(
              value: scopes.contains(id),
              title: Text(_scopeNames[id]!),
              onChanged: sending
                  ? null
                  : (v) => setState(() {
                      revision++;
                      if (v == true) {
                        scopes.add(id);
                      } else {
                        scopes.remove(id);
                      }
                    }),
            ),
          NativeDecision(
            'Request link',
            send,
            widget.refresh,
            key: ValueKey(revision),
          ),
        ],
        if (status.isNotEmpty) Semantics(liveRegion: true, child: Text(status)),
      ],
    );
  }
}
