part of 'main.dart';

String metricText(P166ResultMetricsItem metric) {
  final n = metric.value;
  if (metric.status != 'MEASURED' || n == null || !n.isFinite) {
    return 'Unavailable';
  }
  if (metric.unit == 'ratio') {
    return NumberFormat.decimalPercentPattern(decimalDigits: 1).format(n);
  }
  return '${NumberFormat('#,##0.##').format(n)} ${metric.unit}';
}

class PerformanceCard extends StatefulWidget {
  const PerformanceCard(
    this.sdk,
    this.subject,
    this.firm, {
    super.key,
    this.initialDays = 30,
    this.initialCompare = false,
  });
  final int initialDays;
  final bool initialCompare;
  final ManagerClient sdk;
  final String subject;
  final String? firm;
  @override
  State<PerformanceCard> createState() => _PerformanceState();
}

class _PerformanceState extends State<PerformanceCard> {
  late int days = widget.initialDays;
  late bool compare = widget.initialCompare;
  final now = DateTime.now().toUtc();
  Future<P166Result> read(bool previous) async {
    final to = now.subtract(Duration(days: previous ? days : 0));
    final from = to
        .subtract(Duration(days: days))
        .add(const Duration(microseconds: 1));
    final p = await widget.sdk.p166(
      query: P166Query({
        'firm_id': ?widget.firm,
        'from': from.toIso8601String(),
        'to': to.toIso8601String(),
      }),
    );
    if (p.subject.id != widget.subject ||
        p.subject.type != (widget.firm == null ? 'ACCOUNT' : 'FIRM')) {
      throw const GatewayError(403, 'WRONG_SUBJECT');
    }
    return p;
  }

  Widget measures(P166Result current, [P166Result? previous]) => Column(
    children: [
      Text('${when(current.period.from)} – ${when(current.period.to)}'),
      if (previous != null)
        Text(
          'Previous · ${when(previous.period.from)} – ${when(previous.period.to)}',
        ),
      for (final m in current.metrics)
        Builder(
          builder: (context) {
            final earlier = m.key == 'capacity'
                ? null
                : previous?.metrics
                      .where((a) => a.key == m.key && a.unit == m.unit)
                      .firstOrNull;
            final progress = m.unit == 'ratio' && m.status == 'MEASURED'
                ? m.value?.toDouble()
                : null;
            return ExpansionTile(
              title: Text(
                "${title(m.key)}${m.key == 'capacity' ? ' · Now' : ''}",
              ),
              subtitle: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(metricText(m)),
                  if (progress != null && progress >= 0 && progress <= 1)
                    LinearProgressIndicator(
                      value: progress,
                      semanticsLabel: title(m.key),
                      semanticsValue: metricText(m),
                    ),
                  if (earlier != null)
                    Text('Previous · ${metricText(earlier)}'),
                ],
              ),
              children: [
                _fact(
                  m.definition,
                  '${m.source} · ${m.sample_size} observations',
                ),
                if (m.numerator != null && m.denominator != null)
                  Text('${m.numerator} of ${m.denominator}'),
                if (m.note != null) Text(m.note!),
                if (m.key == 'maintenance_resolution')
                  for (final pair
                      in m.breakdown?.entries ?? <MapEntry<String, dynamic>>[])
                    if (pair.value is Json)
                      _fact(
                        title(pair.key),
                        "${pair.value['median_hours']} hours · ${pair.value['count']} completed",
                      ),
              ],
            );
          },
        ),
    ],
  );
  @override
  Widget build(BuildContext context) => Card(
    child: ExpansionTile(
      title: Text(widget.firm == null ? 'My performance' : 'Firm performance'),
      children: [
        Wrap(
          spacing: 6,
          children: [
            for (final n in [7, 30, 90, 365])
              ChoiceChip(
                label: Text('$n days'),
                selected: days == n,
                onSelected: (_) => setState(() => days = n),
              ),
          ],
        ),
        SwitchListTile(
          value: compare,
          title: const Text('Compare previous period'),
          onChanged: (v) => setState(() => compare = v),
        ),
        Load(
          key: ValueKey(days),
          () => read(false),
          (current) => compare
              ? Load(() => read(true), (earlier) => measures(current, earlier))
              : measures(current),
        ),
      ],
    ),
  );
}

class DirectoryCheck extends StatefulWidget {
  const DirectoryCheck(this.sdk, this.id, {super.key});
  final ManagerClient sdk;
  final String id;
  @override
  State<DirectoryCheck> createState() => _DirectoryState();
}

class _DirectoryState extends State<DirectoryCheck> {
  String edit = '', code = '';
  String? cursor;
  @override
  Widget build(BuildContext context) => ExpansionTile(
    title: const Text('Check directory visibility'),
    childrenPadding: const EdgeInsets.symmetric(vertical: 12),
    children: [
      TextField(
        decoration: const InputDecoration(
          labelText: 'Region code',
          hintText: 'NG-LA',
        ),
        onChanged: (v) => edit = v.trim().toUpperCase(),
      ),
      OutlinedButton(
        onPressed: () => setState(() {
          code = edit;
          cursor = null;
        }),
        child: const Text('Check region'),
      ),
      if (code.isNotEmpty)
        Load(
          key: ValueKey('$code.$cursor'),
          () => widget.sdk.p064(
            query: P064Query({
              'region_code': code,
              'limit': 40,
              'cursor': ?cursor,
            }),
          ),
          (page) => page.items.any((r) => r.profile_id == widget.id)
              ? Text('Your profile appears in $code.')
              : page.next_cursor == null
              ? Text('No listing found for $code.')
              : TextButton(
                  onPressed: () => setState(() => cursor = page.next_cursor),
                  child: const Text('Check next results'),
                ),
        ),
    ],
  );
}

class PersonalSettings extends StatelessWidget {
  const PersonalSettings(this.sdk, this.me, this.updated, {super.key});
  final ManagerClient sdk;
  final P142Result me;
  final ValueChanged<P142Result> updated;
  @override
  Widget build(BuildContext context) => ExpansionTile(
    title: const Text('Personal settings'),
    childrenPadding: const EdgeInsets.symmetric(vertical: 12),
    children: [
      Load(() => sdk.p142(), (fresh) {
        if (fresh.id != me.id) {
          return const Text('Sign in again to check your account.');
        }
        return _PersonalForm(sdk, fresh, updated, key: ValueKey(fresh.version));
      }),
    ],
  );
}

class _PersonalForm extends StatefulWidget {
  const _PersonalForm(this.sdk, this.me, this.updated, {super.key});
  final ManagerClient sdk;
  final P142Result me;
  final ValueChanged<P142Result> updated;
  @override
  State<_PersonalForm> createState() => _PersonalFormState();
}

class _PersonalFormState extends State<_PersonalForm> {
  late String name = widget.me.display_name,
      locale = widget.me.locale,
      zone = widget.me.timezone;
  @override
  Widget build(BuildContext context) => Column(
    crossAxisAlignment: CrossAxisAlignment.stretch,
    children: [
      TextFormField(
        initialValue: name,
        maxLength: 120,
        decoration: const InputDecoration(labelText: 'Display name'),
        onChanged: (v) => name = v.trim(),
      ),
      const SizedBox(height: 12),
      TextFormField(
        initialValue: locale,
        decoration: const InputDecoration(
          labelText: 'Language and region',
          hintText: 'en-NG',
        ),
        onChanged: (v) => locale = v.trim(),
      ),
      const SizedBox(height: 12),
      TextFormField(
        initialValue: zone,
        decoration: const InputDecoration(
          labelText: 'Time zone',
          hintText: 'Africa/Lagos',
        ),
        onChanged: (v) => zone = v.trim(),
      ),
      const SizedBox(height: 12),
      NativeDecision('Save settings', (key) async {
        if (name.length < 2 ||
            !RegExp(r'^[a-z]{2}(-[A-Z]{2})?$').hasMatch(locale) ||
            zone.isEmpty) {
          throw const GatewayError(422, 'INVALID_SETTINGS');
        }
        final submitted = (
          name: name,
          locale: locale,
          zone: zone,
          version: widget.me.version,
        );
        final updated = await widget.sdk.p143(
          key: key,
          body: P143Body({
            'display_name': submitted.name,
            'locale': submitted.locale,
            'timezone': submitted.zone,
            'version': submitted.version,
          }),
        );
        if (updated.id != widget.me.id) {
          throw const GatewayError(403, 'WRONG_ACCOUNT');
        }
        if (updated.version != submitted.version + 1 ||
            updated.display_name != submitted.name ||
            updated.timezone != submitted.zone ||
            updated.locale != submitted.locale) {
          throw const GatewayError(409, 'VERSION_CONFLICT');
        }
        if (mounted) widget.updated(P142Result(updated.data));
      }, () {}),
    ],
  );
}
