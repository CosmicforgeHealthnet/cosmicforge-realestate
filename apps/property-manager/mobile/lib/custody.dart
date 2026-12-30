part of 'main.dart';

class CustodyPanel extends StatefulWidget {
  const CustodyPanel(this.g, this.x, this.user, this.reload, {super.key});
  final Gateway g;
  final P167ResultItemsItem x;
  final String user;
  final VoidCallback reload;
  @override
  State<CustodyPanel> createState() => _CustodyState();
}

class _CustodyState extends State<CustodyPanel> {
  ManagerClient get sdk => widget.g.sdk;
  P167ResultItemsItem get x => widget.x;
  Json get scope => {
    'mandate_id': x.mandate_id,
    'mandate_source': x.mandate_source,
  };
  bool matches(Json r) =>
      r['mandate_id'] == x.mandate_id &&
      r['mandate_source'] == x.mandate_source &&
      r['property_id'] == x.property_id;
  DateTime? occurred;
  String panel = '';
  Future<void> selectTime() async {
    final now = DateTime.now();
    final day = await showDatePicker(
      context: context,
      firstDate: DateTime(1900),
      lastDate: now,
      initialDate: occurred ?? now,
    );
    if (day == null || !mounted) return;
    final time = await showTimePicker(
      context: context,
      initialTime: TimeOfDay.fromDateTime(occurred ?? now),
    );
    if (time != null && mounted) {
      setState(
        () => occurred = DateTime(
          day.year,
          day.month,
          day.day,
          time.hour,
          time.minute,
        ),
      );
    }
  }

  @override
  Widget build(BuildContext context) => ExpansionTile(
    title: const Text('Access and incidents'),
    children: [
      Wrap(
        spacing: 8,
        children: [
          for (final s in ['Keys', 'Insurance incidents'])
            ChoiceChip(
              label: Text(s),
              selected: panel == s,
              onSelected: (_) => setState(() => panel = s),
            ),
        ],
      ),
      if (panel == 'Keys') ...[
        const Text('Keep codes, PINs and passwords out of this register.'),
        _CommandForm(
          'Record key received',
          ['label'],
          {
            'kind': [
              'PHYSICAL_KEY',
              'ACCESS_CARD',
              'LOCKBOX',
              'SMART_ACCESS_GRANT',
              'REMOTE_CONTROL',
            ],
          },
          (values, key) async {
            await sdk.p121(body: P121Body({...scope, ...values}), key: key);
          },
          widget.reload,
          key: const ValueKey('newkey'),
        ),
        Load(
          () => sdk.p120(),
          (d) => records(
            d.items.where((k) => matches(k.data)).map((k) {
              final path = {'key_id': k.id};
              return ExpansionTile(
                title: Text(k.label),
                subtitle: Text('${title(k.kind)} · ${title(k.state)}'),
                children: [
                  if (k.state == 'IN_CUSTODY' &&
                      k.custodian_id == widget.user) ...[
                    if (x.firm_id != null)
                      ExpansionTile(
                        title: const Text('Transfer custody'),
                        children: [
                          Load(
                            () => sdk.p095(
                              path: P095Path({'firm_id': x.firm_id}),
                            ),
                            (team) => records(
                              team.items
                                  .where(
                                    (a) =>
                                        a.account_id != widget.user &&
                                        a.state == 'ACTIVE',
                                  )
                                  .map(
                                    (a) => NativeDecision(
                                      'Transfer to ${a.display_name}',
                                      (key) async {
                                        await sdk.p124(
                                          key: key,
                                          path: P124Path(path),
                                          body: P124Body({
                                            'version': k.version,
                                            'to_account_id': a.account_id,
                                          }),
                                        );
                                      },
                                      widget.reload,
                                    ),
                                  ),
                            ),
                          ),
                        ],
                      ),
                    _Reason(
                      'Record return',
                      (note, key) => sdk.p123(
                        key: key,
                        path: P123Path(path),
                        body: P123Body({'version': k.version, 'note': note}),
                      ),
                      widget.reload,
                    ),
                    _Reason(
                      'Report compromise',
                      (note, key) => sdk.p122(
                        key: key,
                        path: P122Path(path),
                        body: P122Body({'version': k.version, 'note': note}),
                      ),
                      widget.reload,
                    ),
                  ],
                ],
              );
            }),
          ),
        ),
      ],
      if (panel == 'Insurance incidents') ...[
        const Text('Only the insurer or property source confirms settlement.'),
        TextButton.icon(
          icon: const Icon(Icons.event),
          onPressed: selectTime,
          label: Text(
            occurred == null
                ? 'Choose incident date and time'
                : when(occurred!.toIso8601String()),
          ),
        ),
        _CommandForm(
          'Report an incident',
          ['description'],
          {
            'incident_type': [
              'WATER_DAMAGE',
              'FIRE',
              'THEFT',
              'STORM',
              'ACCIDENTAL_DAMAGE',
              'LIABILITY',
              'OTHER',
            ],
          },
          (values, key) async {
            if (occurred == null || occurred!.isAfter(DateTime.now())) {
              throw const GatewayError(422, 'INVALID_TIME');
            }
            await sdk.p118(
              key: key,
              body: P118Body({
                ...scope,
                ...values,
                'occurred_at': occurred!.toUtc().toIso8601String(),
              }),
            );
          },
          widget.reload,
          key: const ValueKey('newincident'),
        ),
        Load(
          () => sdk.p117(),
          (d) => records(
            d.items
                .where((r) => matches(r.data))
                .map(
                  (r) => ExpansionTile(
                    title: Text(title(r.incident_type)),
                    subtitle: Text(
                      '${title(r.state)} · ${when(r.occurred_at)}',
                    ),
                    children: [
                      Text(r.description),
                      Text('${r.evidence_media?.length ?? 0} supporting files'),
                      AttachProof(
                        widget.g,
                        incident: r.id,
                        complete: widget.reload,
                      ),
                    ],
                  ),
                ),
          ),
        ),
      ],
    ],
  );
}

class TrustPanel extends StatefulWidget {
  const TrustPanel(this.sdk, this.reload, {super.key});
  final ManagerClient sdk;
  final VoidCallback reload;
  @override
  State<TrustPanel> createState() => _TrustPanelState();
}

class _TrustPanelState extends State<TrustPanel> {
  final reported = <String>{};
  @override
  Widget build(BuildContext context) => ExpansionTile(
    title: const Text('Complaints and ratings'),
    children: [
      const Text('Complaints'),
      Load(
        () => widget.sdk.p052(),
        (d) => records(
          d.items.map(
            (c) => ExpansionTile(
              title: Text(title(c.category)),
              subtitle: Text(title(c.state)),
              children: [
                Text(c.description),
                if (c.restricted)
                  const Text('Restrictions apply to your profile.'),
                if (c.state == 'UPHELD')
                  _Reason(
                    'Appeal decision',
                    (note, key) => widget.sdk.p053(
                      key: key,
                      path: P053Path({'complaint_id': c.id}),
                      body: P053Body({'note': note}),
                    ),
                    widget.reload,
                  ),
              ],
            ),
          ),
        ),
      ),
      const Text('Ratings'),
      Load(
        () => widget.sdk.p233(),
        (d) => records(
          d.items.map(
            (r) => ExpansionTile(
              title: Text('${r.score} · ${title(r.mandate_source)}'),
              subtitle: Text(when(r.created_at)),
              children: [
                if (r.comment != null) Text(r.comment!),
                if (reported.contains(r.id))
                  const Text('Moderation requested')
                else
                  _Reason(
                    'Report rating',
                    (note, key) => widget.sdk.p234(
                      key: key,
                      path: P234Path({'rating_id': r.id}),
                      body: P234Body({'note': note}),
                    ),
                    () => setState(() => reported.add(r.id)),
                  ),
              ],
            ),
          ),
        ),
      ),
    ],
  );
}
