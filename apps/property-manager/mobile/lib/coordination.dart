part of 'main.dart';

class ConversationPanel extends StatefulWidget {
  const ConversationPanel(this.sdk, this.x, this.reload, {super.key});
  final ManagerClient sdk;
  final P167ResultItemsItem x;
  final VoidCallback reload;
  @override
  State<ConversationPanel> createState() => _ConversationState();
}

class _ConversationState extends State<ConversationPanel> {
  ManagerClient get sdk => widget.sdk;
  P167ResultItemsItem get x => widget.x;
  Json get scope => {
    'mandate_id': x.mandate_id,
    'mandate_source': x.mandate_source,
  };
  bool matches(Json c) =>
      c['mandate_id'] == x.mandate_id &&
      c['mandate_source'] == x.mandate_source &&
      c['property_id'] == x.property_id;
  static const domains = {
    'OWNER': 'individual-owner',
    'MANAGER': 'property-manager',
    'STAFF': 'property-manager',
    'TENANT': 'marketplace',
    'GUEST': 'marketplace',
    'PROVIDER': 'artisan',
    'PROFESSIONAL': 'professional-services',
    'ORGANISATION': 'business-operations',
  };
  String? id;
  final pages = <String>[];
  @override
  Widget build(BuildContext context) {
    final path = {'context_id': id};
    return ExpansionTile(
      title: const Text('CF Meet conversations'),
      children: [
        const Text(
          'Prepare property participants here. Joining is unavailable until CF Meet is connected.',
        ),
        _CommandForm(
          'Create conversation',
          ['title'],
          {
            'purpose': [
              'GENERAL',
              'MAINTENANCE',
              'VIEWING',
              'TENANCY',
              'INSPECTION',
              'INCIDENT',
              'HANDOVER',
              'BOOKING',
            ],
          },
          (v, key) async {
            await sdk.p047(body: P047Body({...scope, ...v}), key: key);
          },
          widget.reload,
          key: const ValueKey('context'),
        ),
        if (id == null)
          Load(
            () => sdk.p046(
              query: P046Query({
                ...scope,
                'limit': 20,
                if (pages.isNotEmpty) 'cursor': pages.last,
              }),
            ),
            (r) => Column(
              children: [
                records(
                  r.items
                      .where((c) => matches(c.data))
                      .map(
                        (c) => ListTile(
                          title: Text(c.title),
                          subtitle: Text(title(c.state)),
                          onTap: () => setState(() => id = c.id),
                        ),
                      ),
                ),
                if (pages.isNotEmpty || r.next_cursor != null)
                  Wrap(
                    crossAxisAlignment: WrapCrossAlignment.center,
                    children: [
                      TextButton(
                        onPressed: pages.isEmpty
                            ? null
                            : () => setState(() => pages.removeLast()),
                        child: const Text('Newer conversations'),
                      ),
                      Text('Page ${pages.length + 1}'),
                      TextButton(
                        onPressed: r.next_cursor == null
                            ? null
                            : () => setState(() => pages.add(r.next_cursor!)),
                        child: const Text('Older conversations'),
                      ),
                    ],
                  ),
              ],
            ),
            key: ValueKey(pages.length),
          )
        else ...[
          TextButton(
            onPressed: () => setState(() => id = null),
            child: const Text('Back to conversations'),
          ),
          Load(() => sdk.p048(path: P048Path(path)), (c) {
            if (c.id != id || !matches(c.data)) {
              return const Text('This conversation is unavailable.');
            }
            return Column(
              children: [
                ListTile(title: Text(c.title), subtitle: Text(title(c.state))),
                for (final p
                    in c.participants ?? <P048ResultParticipantsItem>[])
                  ExpansionTile(
                    title: Text(title(p.role)),
                    subtitle: Text(
                      p.revoked_at == null ? 'Registered' : 'Revoked',
                    ),
                    children: [
                      SelectableText(p.participant_ref),
                      Text(when(p.granted_at)),
                      if (p.revoked_at == null && c.state != 'CLOSED')
                        _Reason(
                          'Revoke participant',
                          (note, key) => sdk.p051(
                            key: key,
                            path: P051Path({...path, 'participant_id': p.id}),
                            body: P051Body({'reason': note}),
                          ),
                          widget.reload,
                        ),
                    ],
                  ),
                if (c.state != 'CLOSED') ...[
                  _CommandForm(
                    'Add participant',
                    ['account_reference'],
                    {'role': domains.keys.toList()},
                    (v, key) async {
                      await sdk.p050(
                        key: key,
                        path: P050Path(path),
                        body: P050Body({
                          'participant_domain': domains[v['role']],
                          'participant_ref': v['account_reference'],
                          'role': v['role'],
                        }),
                      );
                    },
                    widget.reload,
                    key: ValueKey(id),
                  ),
                  _Reason(
                    'Close and revoke everyone',
                    (note, key) => sdk.p049(
                      key: key,
                      path: P049Path(path),
                      body: P049Body({'reason': note}),
                    ),
                    widget.reload,
                  ),
                ],
              ],
            );
          }, key: ValueKey(id)),
        ],
      ],
    );
  }
}

String _checkId() =>
    intent().replaceAll(RegExp('[^a-zA-Z0-9]'), '').toLowerCase();

class ChecklistEditor extends StatefulWidget {
  const ChecklistEditor(
    this.sdk,
    this.firm,
    this.reload, {
    this.previous,
    super.key,
  });
  final ManagerClient sdk;
  final String? firm;
  final P114ResultItemsItem? previous;
  final VoidCallback reload;
  @override
  State<ChecklistEditor> createState() => _ChecklistState();
}

class _ChecklistState extends State<ChecklistEditor> {
  String name = '', kind = 'ROUTINE';
  late final code = 'PM_${_checkId().toUpperCase()}';
  Json blank() => {
    'key': 'step_${_checkId()}',
    'type': 'PASS_FAIL',
    'required': true,
    'label': '',
  };
  late final items =
      widget.previous?.items?.map<Json>((i) => {...i.data}).toList() ??
      [blank()];
  List<DropdownMenuItem<String>> options(List<String> codes) => [
    for (final c in codes) DropdownMenuItem(value: c, child: Text(title(c))),
  ];
  @override
  Widget build(BuildContext context) {
    final old = widget.previous;
    return ExpansionTile(
      title: Text(
        old == null ? 'New checklist' : '${old.name} · v${old.version_number}',
      ),
      children: [
        if (old == null) ...[
          TextField(
            maxLength: 120,
            decoration: const InputDecoration(labelText: 'Checklist name'),
            onChanged: (v) => name = v.trim(),
          ),
          DropdownButtonFormField<String>(
            initialValue: kind,
            items: options([
              'ROUTINE',
              'MOVE_IN',
              'MOVE_OUT',
              'COMMON_AREA',
              'UTILITY',
              'SAFETY',
              'CLEANING',
              'SECURITY',
              'CONDITION',
            ]),
            onChanged: (v) => kind = v ?? kind,
            decoration: const InputDecoration(labelText: 'Visit type'),
          ),
        ] else
          const Text('Existing inspections keep their original questions.'),
        for (final item in items)
          Card(
            key: ValueKey(item['key']),
            child: Padding(
              padding: const EdgeInsets.all(12),
              child: Column(
                children: [
                  TextFormField(
                    initialValue: item['label'],
                    maxLength: 200,
                    decoration: const InputDecoration(
                      labelText: 'What should be checked?',
                    ),
                    onChanged: (v) => item['label'] = v.trim(),
                  ),
                  DropdownButtonFormField<String>(
                    initialValue: item['type'],
                    decoration: const InputDecoration(labelText: 'Response'),
                    items: options(['PASS_FAIL', 'READING', 'TEXT', 'PHOTO']),
                    onChanged: (v) => item['type'] = v,
                  ),
                  CheckboxListTile(
                    value: item['required'],
                    title: const Text('Required'),
                    onChanged: (v) =>
                        setState(() => item['required'] = v ?? false),
                  ),
                  if (items.length > 1)
                    TextButton(
                      onPressed: () => setState(() => items.remove(item)),
                      child: const Text('Remove'),
                    ),
                ],
              ),
            ),
          ),
        if (items.length < 200)
          TextButton(
            onPressed: () => setState(() => items.add(blank())),
            child: const Text('Add question'),
          ),
        NativeDecision(
          old == null ? 'Create checklist' : 'Publish new version',
          (key) async {
            if (items.any((i) => i['label'].length < 3) ||
                old == null && name.length < 3) {
              throw const GatewayError(422, 'INVALID_CHECKLIST');
            }
            if (old == null) {
              await widget.sdk.p115(
                key: key,
                body: P115Body({
                  'key': code,
                  'name': name,
                  'firm_id': ?widget.firm,
                  'kind': kind,
                  'items': items,
                }),
              );
            } else {
              await widget.sdk.p116(
                key: key,
                path: P116Path({'template_id': old.id}),
                body: P116Body({
                  'base_version_id': old.version_id,
                  'items': items,
                }),
              );
            }
          },
          widget.reload,
        ),
      ],
    );
  }
}
