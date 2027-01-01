part of 'main.dart';

class SourceOffers extends StatefulWidget {
  const SourceOffers(this.sdk, this.reload, {super.key});
  final ManagerClient sdk;
  final VoidCallback reload;
  @override
  State<SourceOffers> createState() => _OffersState();
}

class _OffersState extends State<SourceOffers> {
  ManagerClient get sdk => widget.sdk;
  String source = '', selected = '', capability = '';
  bool get owner => source == 'Owner';
  void choose(String name, String id) => setState(() {
    source = name;
    selected = id;
    capability = '';
  });
  Widget option(String id, String name, String status, String property) =>
      ListTile(
        title: Text(name),
        subtitle: Text('${title(status)} · $property'),
        trailing: const Icon(Icons.chevron_right),
        onTap: () => choose(source, id),
      );
  Widget terms(Json m) {
    if (m['id'] != selected) {
      return const Text('Refresh the mandate and check the property.');
    }
    final path = {'id': selected};
    final canReply = owner ? m['can_respond'] == true : m['state'] == 'OFFERED';
    final active = owner
        ? m['can_record_activity'] == true
        : m['state'] == 'ACTIVE';
    final caps = (m['capabilities'] as List?)?.cast<String>() ?? [];
    final version = m['version'];
    final note = m['agreement_id'] == null
        ? 'Terms unconfirmed. Fee deductions are unavailable.'
        : 'Agreement ${m['agreement_id']}';
    return Column(
      children: [
        ListTile(
          title: Text(owner ? title(m['role_type']) : m['title']),
          subtitle: SelectableText(m['property_id']),
        ),
        Text(
          owner
              ? title(m['owner_status'])
              : '${title(m['state'])} · Organisation ${title(m['business_state'])}',
        ),
        if (m['ends_at'] != null) Text('Ends ${when(m['ends_at'])}'),
        if (owner) ...[
          Text(
            'Starts ${when(m['starts_at'])} · ${title(m['report_schedule'])} reports',
          ),
          Text(
            'Spending limit ${minorAmount(m['spend_limit_minor'], m['currency'])}',
          ),
          Text(
            'Emergency limit ${minorAmount(m['emergency_limit_minor'], m['currency'])} · ${title(m['emergency_rule'])}',
          ),
          if (m['response'] != null)
            Text('Your response · ${title(m['response'])}'),
        ],
        SelectableText(note),
        for (final c in caps)
          ListTile(
            title: Text(title(c.replaceAll(':', ' '))),
            subtitle: active ? const Text('Check live permission') : null,
            onTap: active ? () => setState(() => capability = c) : null,
          ),
        if (active && caps.contains(capability))
          Load(
            () async {
              if (owner) {
                final decision = await sdk.p153(
                  path: P153Path(path),
                  query: P153Query({'capability': capability}),
                );
                return decision.allowed &&
                    decision.assignment_id == m['owner_assignment_id'];
              }
              final r = await sdk.p132(
                path: P132Path(path),
                query: P132Query({'capability': capability}),
              );
              return r.mandate_id == selected &&
                  r.capability == capability &&
                  r.allowed;
            },
            (ok) => Text(
              '${title(capability)} · ${ok ? "Allowed now" : "No permission"}',
            ),
            key: ValueKey(capability),
          ),
        if (canReply && version is int) ...[
          const Text(
            'Acceptance records your decision. Operational access still requires authorisation.',
          ),
          NativeDecision('Accept mandate', (key) async {
            if (owner) {
              await sdk.p151(
                key: key,
                path: P151Path(path),
                body: P151Body({'version': version}),
              );
            } else {
              await sdk.p131(
                key: key,
                path: P131Path(path),
                body: P131Body({'version': version}),
              );
            }
          }, widget.reload),
          _Reason('Decline mandate', (reason, key) async {
            if (reason.length > 500) {
              throw const GatewayError(422, 'REASON_TOO_LONG');
            }
            final body = {'version': version, 'reason': reason};
            if (owner) {
              return sdk.p154(
                key: key,
                path: P154Path(path),
                body: P154Body(body),
              );
            }
            return sdk.p133(
              key: key,
              path: P133Path(path),
              body: P133Body(body),
            );
          }, widget.reload),
        ],
        if (active && !owner && caps.contains('maintenance:write'))
          _CommandForm(
            'Request property maintenance',
            const ['title', 'reason'],
            const {
              'category': [
                'CORRECTIVE',
                'GUEST_REQUEST',
                'SAFETY',
                'INSPECTION_FINDING',
                'QUALITY_ISSUE',
              ],
            },
            (v, key) async {
              await sdk.p134(
                key: key,
                path: P134Path(path),
                body: P134Body({
                  'title': v['title'],
                  'reason': v['reason'],
                  'kind': v['category'],
                }),
              );
            },
            widget.reload,
          ),
        if (active && owner)
          _Reason(
            'Share an update with the owner',
            (text, key) => sdk.p152(
              key: key,
              path: P152Path(path),
              body: P152Body({
                'activity_type': 'OWNER_UPDATE',
                'summary': text,
              }),
            ),
            widget.reload,
          ),
      ],
    );
  }

  @override
  Widget build(BuildContext context) => Card(
    child: ExpansionTile(
      title: const Text('Offers and terms'),
      children: [
        Wrap(
          spacing: 8,
          children: [
            for (final name in ['Owner', 'Business'])
              ChoiceChip(
                label: Text('$name mandates'),
                selected: source == name,
                onSelected: (_) => choose(name, ''),
              ),
          ],
        ),
        if (selected != '')
          TextButton(
            onPressed: () => choose(source, ''),
            child: const Text('Back to offers'),
          ),
        if (source != '' && selected == '')
          owner
              ? _CursorPages<P149Result>(
                  (page) => sdk.p149(query: P149Query(page)),
                  (r) => records(
                    r.items.map(
                      (m) => option(
                        m.id,
                        title(m.role_type),
                        m.response ?? m.owner_status,
                        m.property_id,
                      ),
                    ),
                  ),
                  (r) => r.next_cursor,
                  'mandates',
                )
              : _CursorPages<P129Result>(
                  (page) => sdk.p129(query: P129Query(page)),
                  (r) => records(
                    r.items.map(
                      (m) => option(m.id, m.title, m.state, m.property_id),
                    ),
                  ),
                  (r) => r.next_cursor,
                  'mandates',
                ),
        if (selected != '')
          owner
              ? Load(
                  () => sdk.p150(path: P150Path({'id': selected})),
                  (r) => Column(
                    children: [
                      terms(r.mandate.data),
                      if (r.mandate.id == selected)
                        for (final a in r.activities)
                          ListTile(
                            title: Text(a.summary),
                            subtitle: Text(when(a.created_at)),
                          ),
                    ],
                  ),
                  key: ValueKey('owner.$selected'),
                )
              : Load(
                  () => sdk.p130(path: P130Path({'id': selected})),
                  (r) => Column(
                    children: [
                      terms(r.mandate.data),
                      if (r.mandate.id == selected)
                        for (final a in r.actions)
                          ListTile(
                            title: Text(title(a.action)),
                            subtitle: Text(when(a.created_at)),
                          ),
                    ],
                  ),
                  key: ValueKey('business.$selected'),
                ),
      ],
    ),
  );
}
