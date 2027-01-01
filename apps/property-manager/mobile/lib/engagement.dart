part of 'main.dart';

class _Attachment extends StatelessWidget {
  const _Attachment(this.g, this.path, [this.evidence]);
  final Gateway g;
  final Json path;
  final String? evidence;
  @override
  Widget build(BuildContext context) => _Reason(
    'Save private copy',
    (purpose, key) async {
      final ticket = evidence == null
          ? (await g.sdk.p196(
              key: key,
              path: P196Path(path),
              body: P196Body({'purpose': purpose}),
            )).data
          : (await g.sdk.p217(
              key: key,
              path: P217Path({...path, 'evidence_id': evidence}),
              body: P217Body({'purpose': purpose}),
            )).data;
      await saveProfessionalAttachment(g, ticket);
      return true;
    },
    () {},
    min: 3,
    max: 100,
  );
}

class _Charge extends StatelessWidget {
  const _Charge(this.sdk, this.path, this.done);
  final ManagerClient sdk;
  final Json path;
  final VoidCallback done;
  @override
  Widget build(BuildContext context) =>
      Load(() => sdk.p186(path: P186Path(path)), (c) {
        if (c.id == null || c.id != path['id']) {
          return const Text('Refresh the invoice.');
        }
        return Column(
          children: [
            _fact(c.label ?? 'Charge', title(c.state ?? 'Unknown')),
            if (c.amount_minor != null && c.currency != null)
              Text(minorAmount(c.amount_minor!, c.currency!)),
            _fact('Reason', c.reason),
            _fact('Dispute', c.dispute),
            if (c.disputed_at != null && c.disputed_by_manager != true)
              const Text(
                'The principal opened this dispute. Only they can change it.',
              )
            else if (!['FAILED', 'CANCELLED'].contains(c.state))
              _Reason(
                c.disputed_at == null ? 'Dispute charge' : 'Withdraw dispute',
                (reason, key) {
                  return sdk.p187(
                    key: key,
                    path: P187Path(path),
                    body: P187Body({
                      'open': c.disputed_at == null,
                      'reason': reason,
                    }),
                  );
                },
                done,
                min: 5,
                max: 2000,
              ),
          ],
        );
      });
}

List<String> settlementOptions(P188ResultItemsItem item, DateTime now) {
  if (item.id == null ||
      item.version == null ||
      !['OPEN', 'ANSWERED'].contains(item.state)) {
    return [];
  }
  final by = DateTime.tryParse(item.respond_by ?? '');
  return [
    if (item.state == 'ANSWERED') 'ACCEPT',
    'WITHDRAW',
    if (item.state == 'ANSWERED' || by != null && by.isBefore(now)) 'ESCALATE',
  ];
}

class _Complaint extends StatelessWidget {
  const _Complaint(this.sdk, this.path, this.item, this.done);
  final ManagerClient sdk;
  final Json path;
  final P188ResultItemsItem item;
  final VoidCallback done;
  @override
  Widget build(BuildContext context) {
    final options = settlementOptions(item, DateTime.now());
    return ExpansionTile(
      title: Text(title(item.kind ?? 'Complaint')),
      subtitle: Text(title(item.state ?? 'Unknown')),
      children: [
        _fact('Statement', item.statement),
        _fact('Requested outcome', item.wanted),
        _fact('Response', item.response),
        _fact('Proposal', item.proposal),
        _fact('Resolution', item.resolution),
        if (item.evidence_ids?.isNotEmpty == true)
          _fact('Supporting documents', item.evidence_ids!.length.toString()),
        if (item.state == 'OPEN' && item.respond_by != null)
          _fact('Respond by', when(item.respond_by!)),
        if (options.isNotEmpty)
          _CommandForm(
            'Respond to complaint',
            const ['note'],
            {'action': options},
            (v, key) async {
              await sdk.p190(
                key: key,
                path: P190Path(path),
                body: P190Body({...v, 'version': item.version}),
              );
            },
            done,
          ),
        if (item.appeal_state != null)
          _fact('Appeal', title(item.appeal_state!))
        else if (item.state == 'DISMISSED' && item.id != null)
          _CommandForm(
            'Appeal outcome',
            const ['statement'],
            const {
              'reason': ['WRONG_DECISION', 'NEW_EVIDENCE'],
            },
            (v, key) async {
              await sdk.p189(key: key, path: P189Path(path), body: P189Body(v));
            },
            done,
          ),
      ],
    );
  }
}

class _EngagementCases extends StatefulWidget {
  const _EngagementCases(this.sdk, this.path, this.done);
  final ManagerClient sdk;
  final Json path;
  final VoidCallback done;
  @override
  State<_EngagementCases> createState() => _CasesState();
}

class _CasesState extends State<_EngagementCases> {
  bool approvals = true;
  final cursors = <String>[];
  @override
  Widget build(BuildContext context) {
    final sdk = widget.sdk,
        p = widget.path,
        q = {'limit': '20', 'cursor': ?cursors.lastOrNull};
    Widget list(Iterable<Widget> items, String? next) => Column(
      children: [
        records(items),
        Wrap(
          children: [
            if (cursors.isNotEmpty)
              TextButton(
                onPressed: () => setState(() => cursors.removeLast()),
                child: const Text('Previous page'),
              ),
            if (next?.isNotEmpty == true)
              TextButton(
                onPressed: () => setState(() => cursors.add(next!)),
                child: const Text('Next page'),
              ),
          ],
        ),
      ],
    );
    return ExpansionTile(
      title: const Text('Approvals and escalations'),
      children: [
        Wrap(
          spacing: 6,
          children: [
            for (final v in [true, false])
              ChoiceChip(
                label: Text(v ? 'Approvals' : 'Escalations'),
                selected: approvals == v,
                onSelected: (_) => setState(() {
                  approvals = v;
                  cursors.clear();
                }),
              ),
          ],
        ),
        KeyedSubtree(
          key: ValueKey('$approvals.${cursors.length}'),
          child: approvals
              ? Load(
                  () => sdk.p205(path: P205Path(p), query: P205Query(q)),
                  (a) => list(
                    (a.items ?? []).map(
                      (v) => ExpansionTile(
                        title: Text(v.title ?? 'Decision'),
                        subtitle: Text(title(v.state ?? 'Unknown')),
                        children: [
                          _fact('Details', v.detail),
                          _fact('Decision', v.reason),
                          if (v.amount_minor != null && v.currency != null)
                            Text(minorAmount(v.amount_minor!, v.currency!)),
                        ],
                      ),
                    ),
                    a.next_cursor,
                  ),
                )
              : Load(
                  () => sdk.p207(path: P207Path(p), query: P207Query(q)),
                  (a) => list(
                    (a.items ?? []).map(
                      (v) => ExpansionTile(
                        title: Text(v.title ?? 'Escalation'),
                        subtitle: Text(title(v.state ?? 'Unknown')),
                        children: [
                          _fact('Advice', v.advice),
                          _fact('Resolution', v.resolution),
                          if (v.resolved_at == null)
                            Text(
                              v.acknowledged_at == null
                                  ? 'Acknowledging confirms you read the warning. The issue stays open until it is resolved.'
                                  : 'Receipt confirmed. The issue is still open.',
                            ),

                          if (v.id != null &&
                              v.acknowledged_at == null &&
                              v.resolved_at == null)
                            NativeDecision(
                              'Acknowledge escalation',
                              (key) async {
                                await sdk.p195(
                                  key: key,
                                  path: P195Path({...p, 'id': v.id}),
                                );
                              },
                              widget.done,
                              key: ValueKey(v.id),
                            ),
                        ],
                      ),
                    ),
                    a.next_cursor,
                  ),
                ),
        ),
        CaseComplaint(sdk, p, widget.done, key: ValueKey(p['id'])),
      ],
    );
  }
}

class CaseComplaint extends StatefulWidget {
  const CaseComplaint(this.sdk, this.path, this.done, {super.key});
  final ManagerClient sdk;
  final Json path;
  final VoidCallback done;
  @override
  State<CaseComplaint> createState() => _CaseComplaintState();
}

class _CaseComplaintState extends State<CaseComplaint> {
  final chosen = <String>{};
  String? kind;
  String statement = '', wanted = '';
  bool expanded = false;
  bool get complete =>
      kind != null &&
      statement.runes.length >= 20 &&
      statement.runes.length <= 5000 &&
      wanted.runes.length >= 5 &&
      wanted.runes.length <= 1000;
  @override
  Widget build(BuildContext context) => ExpansionTile(
    title: const Text('Raise a complaint'),
    maintainState: true,
    onExpansionChanged: (open) {
      if (open && !expanded) setState(() => expanded = true);
    },
    children: [
      DropdownButtonFormField<String>(
        isExpanded: true,
        decoration: const InputDecoration(labelText: 'Category'),
        items: [
          for (final k in [
            'SERVICE',
            'DELAY',
            'BILLING',
            'CONDUCT',
            'CONFLICT_OF_INTEREST',
            'CONFIDENTIALITY',
            'REPORT_QUALITY',
            'OTHER',
          ])
            DropdownMenuItem(value: k, child: Text(title(k))),
        ],
        onChanged: (v) => setState(() => kind = v),
      ),
      TextField(
        decoration: const InputDecoration(
          labelText: 'What happened?',
          helperText: 'At least 20 characters',
        ),
        minLines: 3,
        maxLines: 8,
        maxLength: 5000,
        onChanged: (v) => setState(() => statement = v.trim()),
      ),
      TextField(
        decoration: const InputDecoration(
          labelText: 'What would resolve the issue?',
          helperText: 'At least 5 characters',
        ),
        minLines: 2,
        maxLines: 5,
        maxLength: 1000,
        onChanged: (v) => setState(() => wanted = v.trim()),
      ),
      if (expanded)
        Load(() => widget.sdk.p208(path: P208Path(widget.path)), (d) {
          final files = (d.items ?? []).where(
            (file) =>
                file.id != null &&
                file.mandate_id == widget.path['id'] &&
                file.client_visible == true &&
                file.media_id != null &&
                ['ACCEPTED', 'PROVIDED'].contains(file.state),
          );
          if (files.isEmpty) {
            return const Text(
              'No shared documents are available for this complaint.',
            );
          }
          return Column(
            children: [
              const Text(
                'Supporting documents are optional. Selected documents will be retained for review.',
              ),
              for (final file in files)
                CheckboxListTile(
                  title: Text(file.label ?? 'Shared document'),
                  subtitle: Text(
                    [
                      title(file.category ?? 'Other'),
                      if (file.updated_at != null) when(file.updated_at!),
                    ].join(' · '),
                  ),
                  value: chosen.contains(file.id),
                  onChanged: chosen.length >= 30 && !chosen.contains(file.id)
                      ? null
                      : (on) => setState(() {
                          if (on == true) {
                            chosen.add(file.id!);
                          } else {
                            chosen.remove(file.id);
                          }
                        }),
                ),
              Semantics(
                liveRegion: true,
                child: Text('${chosen.length} of 30 selected'),
              ),
            ],
          );
        }),
      if (complete)
        NativeDecision('Submit complaint', (key) async {
          await widget.sdk.p206(
            path: P206Path(widget.path),
            key: key,
            body: P206Body({
              'kind': kind,
              'statement': statement,
              'wanted': wanted,
              'evidence_ids': chosen.toList(),
            }),
          );
        }, widget.done)
      else
        const Text(
          'Choose a category, describe the issue and the outcome you want.',
        ),
    ],
  );
}

class _Conversation extends StatefulWidget {
  const _Conversation(this.sdk, this.scope, this.request, {super.key});
  final ManagerClient sdk;
  final Json scope;
  final String request;
  @override
  State<_Conversation> createState() => _RequestRoomState();
}

class _RequestRoomState extends State<_Conversation> {
  String? room;
  int revision = 0;
  final channels = <String, bool>{
    'messages': false,
    'voice': false,
    'video': false,
  };
  @override
  Widget build(BuildContext context) {
    final sdk = widget.sdk, path = {...widget.scope, 'id': room};
    return ExpansionTile(
      title: const Text('Conversation permissions'),
      children: [
        const Text('Choose which ways the professional may contact you.'),
        for (final channel in channels.keys)
          CheckboxListTile(
            value: channels[channel],
            title: Text(title(channel)),
            onChanged: (v) => setState(() => channels[channel] = v == true),
          ),
        if (room == null)
          NativeDecision('Open conversation', (key) async {
            final created = await sdk.p191(
              path: P191Path(widget.scope),
              key: key,
              body: P191Body({
                ...channels,
                'subject_id': widget.request,
                'subject_type': 'REQUEST',
              }),
            );
            if (created.id == null ||
                created.subject_id != widget.request ||
                created.subject_type != 'REQUEST') {
              throw const GatewayError(409, 'WRONG_ROOM');
            }
            room = created.id;
          }, () => setState(() => revision++))
        else
          Load(
            key: ValueKey('$room.$revision'),
            () => sdk.p192(path: P192Path(path)),
            (r) {
              if (r.id != room ||
                  r.subject_type != 'REQUEST' ||
                  r.subject_id != widget.request) {
                return const Text('This conversation is unavailable.');
              }
              return Column(
                children: [
                  _fact(
                    r.join?.provider ?? 'Communication',
                    r.join?.available == true
                        ? r.join?.modes?.map(title).join(' · ')
                        : r.join?.reason ?? 'Unavailable',
                  ),
                  _fact('Membership', title(r.member_state ?? 'Unknown')),
                  NativeDecision('Update consent', (key) async {
                    await sdk.p193(
                      path: P193Path(path),
                      key: key,
                      body: P193Body({...channels}),
                    );
                  }, () => setState(() => revision++)),
                  NativeDecision('Leave conversation', (key) async {
                    await sdk.p194(path: P194Path(path), key: key);
                  }, () => setState(() => room = null)),
                ],
              );
            },
          ),
      ],
    );
  }
}
