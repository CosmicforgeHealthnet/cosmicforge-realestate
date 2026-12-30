part of 'main.dart';

typedef PropertyControlChoice = P290ResultItemsItem;
const _eligible = {
  'viewing_request',
  'tenancy',
  'shortlet_booking',
  'maintenance_job',
};
String _detail(PropertyControlChoice x) => [
  x.label,
  if (x.purpose != null) title(x.purpose!),
  title(x.state),
  if (x.starts_at != null)
    DateFormat.yMMMd().add_jm().format(DateTime.parse(x.starts_at!).toLocal()),
  if (x.ends_at != null)
    DateFormat.yMMMd().add_jm().format(DateTime.parse(x.ends_at!).toLocal()),
  ?x.starts_on,
  ?x.ends_on,
  x.id.substring(x.id.length > 6 ? x.id.length - 6 : 0),
].join(' · ');
Json accessWindow(
  PropertyControlChoice visit,
  String device,
  DateTime start,
  DateTime end,
) {
  if (!_eligible.contains(visit.kind) ||
      device.isEmpty ||
      !end.isAfter(start) ||
      !end.isAfter(DateTime.now()) ||
      (visit.kind == 'maintenance_job' &&
          end.difference(start) > const Duration(days: 14)) ||
      (visit.starts_at != null &&
          start.isBefore(
            DateTime.parse(
              visit.starts_at!,
            ).subtract(const Duration(minutes: 30)),
          )) ||
      (visit.ends_at != null &&
          end.isAfter(
            DateTime.parse(visit.ends_at!).add(const Duration(minutes: 30)),
          ))) {
    throw const GatewayError(422, 'OUTSIDE_RELATION_PERIOD');
  }
  return {
    'device_id': device,
    'relation_type': visit.kind,
    'relation_id': visit.id,
    'starts_at': start.toUtc().toIso8601String(),
    'ends_at': end.toUtc().toIso8601String(),
  };
}

List<String> revokeReasons(PropertyControlChoice x) => [
  'ACCESS_NO_LONGER_NEEDED',
  'ISSUED_IN_ERROR',
  if (['ISSUED', 'ACTIVE'].contains(x.state)) 'CREDENTIAL_COMPROMISED',
];
typedef _ApplyControl = Future<void> Function(Json, String);

class _Controls extends StatefulWidget {
  const _Controls(this.g, this.d, this.apply, this.done);
  final Gateway g;
  final P290Result d;
  final _ApplyControl apply;
  final VoidCallback done;
  @override
  State<_Controls> createState() => _ControlsState();
}

class _ControlsState extends State<_Controls> {
  String device = '', visit = '';
  DateTime? start, end;
  @override
  Widget build(BuildContext context) {
    final rows = widget.d.items;
    if (widget.d.control == 'REQUEST') {
      final devices = {
        for (final x in rows)
          if (x.kind == 'DEVICE') x.id: _detail(x),
      };
      final visits = {
        for (final x in rows)
          if (_eligible.contains(x.kind)) x.id: x,
      };
      if (devices.isEmpty || visits.isEmpty) {
        return const Text(
          'A current visit, stay, tenancy or job and an active access device are required.',
        );
      }
      return Column(
        children: [
          const Text(
            'The owner must approve before access is issued. Choose a window within the booking or tenancy. Allow up to 30 minutes either side of a viewing or up to 14 days for a contractor.',
          ),
          _choose('Access device', devices, (v) => setState(() => device = v)),
          _choose('Visit or occupancy', {
            for (final x in visits.values) x.id: _detail(x),
          }, (v) => setState(() => visit = v)),
          if (visits[visit] != null) Text(_detail(visits[visit]!)),
          _LocalTime('Access starts', start, (v) => setState(() => start = v)),
          _LocalTime('Access ends', end, (v) => setState(() => end = v)),
          NativeDecision('Ask the owner for access', (key) async {
            if (!devices.containsKey(device) ||
                !visits.containsKey(visit) ||
                start == null ||
                end == null) {
              throw const GatewayError(422, 'MISSING_FIELDS');
            }
            await widget.apply(
              accessWindow(visits[visit]!, device, start!, end!),
              key,
            );
          }, widget.done),
        ],
      );
    }
    return records([
      for (final x in rows)
        if (x.version != null)
          if (widget.d.control == 'REVOKE' && x.kind == 'GRANT')
            ExpansionTile(
              key: ValueKey(x.id),
              title: Text(_detail(x)),
              children: [
                const Text(
                  'Confirm your identity first. The owner will be notified. A compromised credential triggers a security alert. Active residents and guests have additional protection.',
                ),
                _CommandForm(
                  'Revoke access',
                  const [],
                  {'reason': revokeReasons(x)},
                  (v, key) => widget.apply({
                    'grant_id': x.id,
                    'version': x.version,
                    'reason_code': v['reason'],
                    'compromised': v['reason'] == 'CREDENTIAL_COMPROMISED',
                  }, key),
                  widget.done,
                ),
              ],
            )
          else if (widget.d.control == 'POLICY' &&
              x.kind == 'POLICY' &&
              x.currency != null)
            _Claim(x, widget.g, widget.apply, widget.done, key: ValueKey(x.id)),
    ]);
  }
}

Json incidentTerms(
  PropertyControlChoice x,
  DateTime occurred,
  String amount,
  String description,
  String incident,
) {
  final date = occurred.toLocal().toIso8601String().substring(0, 10);
  final value = inputMinor(amount, x.currency!);
  if (value <= 0 ||
      (x.coverage_minor != null && x.coverage_minor! < value) ||
      description.trim().length < 5 ||
      incident.isEmpty ||
      occurred.isAfter(DateTime.now()) ||
      x.starts_on != null && date.compareTo(x.starts_on!) < 0 ||
      x.ends_on != null && date.compareTo(x.ends_on!) > 0) {
    throw const GatewayError(422, 'CHECK_CLAIM_AND_COVER');
  }
  return {
    'policy_id': x.id,
    'version': x.version,
    'description': description.trim(),
    'incident_type': incident,
    'occurred_at': occurred.toUtc().toIso8601String(),
    'incident_date': date,
    'claimed_minor': value,
    'currency': x.currency,
  };
}

class _Claim extends StatefulWidget {
  const _Claim(this.x, this.g, this.apply, this.done, {super.key});
  final PropertyControlChoice x;
  final Gateway g;
  final _ApplyControl apply;
  final VoidCallback done;
  @override
  State<_Claim> createState() => _ClaimState();
}

class _ClaimState extends State<_Claim> {
  String type = '', amount = '', description = '', progress = '';
  DateTime? occurred;
  String? evidence;
  bool busy = false;
  void notify(String text) {
    if (mounted) setState(() => progress = text);
  }

  Future<void> attach(bool camera) async {
    setState(() => busy = true);
    try {
      final bytes = await chooseProof(camera);
      if (bytes == null) return;
      evidence = null;
      evidence = await uploadMedia(
        widget.g,
        bytes,
        intent(),
        'WORK_EVIDENCE',
        notify,
      );
      notify('Security scan passed');
    } catch (e) {
      notify(
        'Unable to verify this file. Select a PDF, JPEG or PNG up to 15 MB and try again.',
      );
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final x = widget.x;
    return ExpansionTile(
      title: Text(_detail(x)),
      children: [
        const Text(
          'Record the incident against the owner’s policy. Contact the insurer separately to submit a claim.',
        ),
        if (x.coverage_minor != null)
          Text('Policy cover · ${minorAmount(x.coverage_minor!, x.currency!)}'),
        _choose('Incident', {
          for (final k in ['FIRE', 'FLOOD', 'THEFT', 'DAMAGE', 'OTHER'])
            k: title(k),
        }, (v) => type = v),
        _LocalTime(
          'When it happened',
          occurred,
          (v) => setState(() => occurred = v),
          past: true,
        ),
        TextField(
          decoration: const InputDecoration(labelText: 'What happened'),
          maxLength: 4000,
          maxLines: 3,
          onChanged: (v) => description = v,
        ),
        TextField(
          decoration: InputDecoration(
            labelText: 'Amount claimed in ${x.currency!}',
          ),
          keyboardType: const TextInputType.numberWithOptions(decimal: true),
          onChanged: (v) => amount = v,
        ),
        Wrap(
          children: [
            TextButton(
              onPressed: busy ? null : () => attach(false),
              child: const Text('Choose evidence'),
            ),
            TextButton(
              onPressed: busy ? null : () => attach(true),
              child: const Text('Take photo'),
            ),
          ],
        ),
        Semantics(liveRegion: true, child: Text(progress)),
        if (evidence != null && !busy)
          NativeDecision('Record a claim', (key) async {
            if (occurred == null || evidence == null) {
              throw const GatewayError(422, 'MISSING_FIELDS');
            }
            await widget.apply({
              ...incidentTerms(x, occurred!, amount, description, type),
              'evidence_refs': [evidence],
            }, key);
          }, widget.done),
      ],
    );
  }
}
