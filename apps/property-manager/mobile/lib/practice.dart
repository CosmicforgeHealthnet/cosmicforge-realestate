part of 'main.dart';

int inputMinor(String text, String currency) {
  if (!RegExp(r'^[A-Z]{3}$').hasMatch(currency) ||
      !RegExp(r'^[0-9]+([.][0-9]+)?$').hasMatch(text)) {
    throw const GatewayError(400, 'INVALID_AMOUNT');
  }
  final decimals = NumberFormat.currency(name: currency).decimalDigits!;
  final parts = text.split('.');
  final fraction = parts.length == 1 ? '' : parts.last;
  if (fraction.length > decimals) {
    throw const GatewayError(400, 'INVALID_AMOUNT');
  }
  final n = int.tryParse(parts.first + fraction.padRight(decimals, '0'));
  if (n == null || n <= 0) throw const GatewayError(400, 'INVALID_AMOUNT');
  return n;
}

const _services = {
  'service_code': [
    'LONG_LET_MANAGEMENT',
    'SHORT_LET_MANAGEMENT',
    'COMMERCIAL_MANAGEMENT',
    'LAND_MANAGEMENT',
    'HOSPITALITY_OPERATIONS',
    'INSPECTION',
  ],
  'property_category': [
    'RESIDENTIAL',
    'COMMERCIAL',
    'LAND',
    'HOSPITALITY',
    'MIXED',
  ],
};

class PracticePanel extends StatefulWidget {
  const PracticePanel(this.sdk, this.firm, this.name, this.done, {super.key});
  final ManagerClient sdk;
  final String? firm;
  final String name;
  final VoidCallback done;
  @override
  State<PracticePanel> createState() => _PracticeState();
}

class _PracticeState extends State<PracticePanel> {
  ManagerClient get sdk => widget.sdk;
  Json get scope => {'firm_id': ?widget.firm};
  bool consent = false;
  Future<P228Result?> profile() async {
    try {
      return await sdk.p228(query: P228Query(scope));
    } on GatewayError catch (e) {
      if (e.code == 'PROFILE_NOT_FOUND') return null;
      rethrow;
    }
  }

  Widget publicView(String id) {
    final path = {'profile_id': id};
    return ExpansionTile(
      title: const Text('Public profile'),
      children: [
        DirectoryCheck(sdk, id),
        Load(
          () => sdk.p065(path: P065Path(path)),
          (p) => ListTile(title: Text(p.display_name), subtitle: Text(p.bio)),
        ),
        Load(
          () => sdk.p066(path: P066Path(path)),
          (d) => records(
            d.items.map(
              (a) => ListTile(
                title: Text(title(a.service_code)),
                subtitle: Text('${a.region_code} · ${a.units_available} units'),
              ),
            ),
          ),
        ),
        Load(
          () => sdk.p067(path: P067Path(path)),
          (d) => records(
            d.items.map(
              (p) => ListTile(title: Text(p.name), subtitle: Text(p.terms)),
            ),
          ),
        ),
      ],
    );
  }

  Widget serviceAreas() => ExpansionTile(
    title: const Text('Service areas'),
    children: [
      _CommandForm('Add area', ['region_code'], {}, (v, key) async {
        await sdk.p251(body: P251Body({...scope, ...v}), key: key);
      }, widget.done),
      Load(
        () => sdk.p250(query: P250Query(scope)),
        (d) => records(
          d.items.map(
            (a) => ListTile(
              title: Text(a.region_code),
              subtitle: Text(a.city),
              trailing: NativeDecision(a.active ? 'Pause' : 'Resume', (
                key,
              ) async {
                await sdk.p252(
                  key: key,
                  path: P252Path({'area_id': a.id}),
                  body: P252Body({'active': !a.active, 'version': a.version}),
                );
              }, widget.done),
            ),
          ),
        ),
      ),
    ],
  );
  Widget capacity() => ExpansionTile(
    title: const Text('Capacity'),
    children: [
      _CommandForm(
        'Set capacity',
        ['region_code', 'maximum_units'],
        _services,
        (v, key) async {
          final max = int.tryParse(v.remove('maximum_units')) ?? 0;
          if (max < 1) throw const GatewayError(422, 'INVALID_UNITS');
          await sdk.p043(
            key: key,
            body: P043Body({...scope, ...v, 'max_units': max}),
          );
        },
        widget.done,
      ),
      Load(
        () => sdk.p042(query: P042Query(scope)),
        (d) => records(
          d.items.map(
            (c) => ExpansionTile(
              title: Text('${title(c.service_code)} · ${c.region_code}'),
              subtitle: Text('${c.units_in_use} of ${c.max_units} in use'),
              children: [
                _Reason('Change maximum units', (text, key) {
                  final n = int.tryParse(text) ?? 0;
                  if (n < c.units_in_use || n < 1) {
                    throw const GatewayError(422, 'INVALID_UNITS');
                  }
                  return sdk.p044(
                    key: key,
                    path: P044Path({'rule_id': c.id}),
                    body: P044Body({'version': c.version, 'max_units': n}),
                  );
                }, widget.done),
                NativeDecision(c.active ? 'Pause intake' : 'Resume intake', (
                  key,
                ) async {
                  await sdk.p044(
                    key: key,
                    path: P044Path({'rule_id': c.id}),
                    body: P044Body({'active': !c.active, 'version': c.version}),
                  );
                }, widget.done),
              ],
            ),
          ),
        ),
      ),
    ],
  );
  Widget packages() => ExpansionTile(
    title: const Text('Packages and pricing'),
    children: [
      _CommandForm(
        'Create package',
        ['name', 'description', 'terms'],
        _services,
        (v, key) async {
          await sdk.p156(
            key: key,
            body: P156Body({
              ...scope,
              ...v,
              'key': 'PM_${_checkId().toUpperCase()}',
            }),
          );
        },
        widget.done,
      ),
      Load(
        () => sdk.p155(query: P155Query(scope)),
        (d) => records(
          d.items.map((p) {
            final path = {'package_id': p.id};
            return ExpansionTile(
              title: Text(p.current_version?.name ?? title(p.key)),
              subtitle: Text(title(p.state)),
              children: [
                Load(
                  () => sdk.p157(path: P157Path(path)),
                  (r) => Column(
                    children: [
                      for (final v in r.versions ?? [])
                        ListTile(
                          title: Text('${v.name} · v${v.number}'),
                          subtitle: Text('${title(v.state)} · ${v.terms}'),
                        ),
                      if (r.state != 'RETIRED')
                        if (r.current_version?.state == 'DRAFT') ...[
                          _Reason(
                            'Revise draft terms',
                            (text, key) => sdk.p158(
                              key: key,
                              path: P158Path(path),
                              body: P158Body({'terms': text}),
                            ),
                            widget.done,
                          ),
                          NativeDecision('Publish package', (key) async {
                            await sdk.p159(key: key, path: P159Path(path));
                          }, widget.done),
                        ] else
                          _Reason(
                            'Draft new terms',
                            (text, key) => sdk.p161(
                              key: key,
                              path: P161Path(path),
                              body: P161Body({'terms': text}),
                            ),
                            widget.done,
                          ),
                    ],
                  ),
                ),
                if (p.state != 'RETIRED') ...[
                  RateEditor(sdk, p.id, widget.done),
                  Load(
                    () => sdk.p171(query: P171Query(path)),
                    (books) => records(
                      books.items.map((b) {
                        final ref = {'price_book_id': b.id};
                        return ExpansionTile(
                          title: Text('${b.region_code} · ${b.currency}'),
                          subtitle: Text(title(b.state)),
                          children: [
                            Load(
                              () => sdk.p173(path: P173Path(ref)),
                              (book) => Column(
                                children: [
                                  for (final v in book.versions ?? [])
                                    ListTile(
                                      title: Text(
                                        'Version ${v.number} · ${title(v.state)}',
                                      ),
                                      subtitle: Text(
                                        v.from_price_minor == null
                                            ? 'Variable price'
                                            : minorAmount(
                                                v.from_price_minor!,
                                                b.currency,
                                              ),
                                      ),
                                    ),
                                  if (book.versions?.any(
                                        (v) => v.state == 'DRAFT',
                                      ) ==
                                      true)
                                    NativeDecision('Publish price', (
                                      key,
                                    ) async {
                                      await sdk.p175(
                                        key: key,
                                        path: P175Path(ref),
                                      );
                                    }, widget.done),
                                ],
                              ),
                            ),
                            if (b.state != 'RETIRED') ...[
                              RateEditor(sdk, p.id, widget.done, book: b),
                              NativeDecision('Retire prices', (key) async {
                                await sdk.p176(key: key, path: P176Path(ref));
                              }, widget.done),
                            ],
                          ],
                        );
                      }),
                    ),
                  ),
                  if (p.state == 'PUBLISHED')
                    NativeDecision('Retire package', (key) async {
                      await sdk.p160(key: key, path: P160Path(path));
                    }, widget.done),
                ],
              ],
            );
          }),
        ),
      ),
    ],
  );
  @override
  Widget build(BuildContext context) => ExpansionTile(
    title: const Text('Your practice'),
    children: [
      Load(
        profile,
        (p) => Column(
          children: [
            _ProfileEditor(sdk, scope, p, widget.name, widget.done),
            if (p != null) ...[
              Text(title(p.state)),
              serviceAreas(),
              capacity(),
              packages(),
              if (p.state == 'PUBLISHED') ...[
                publicView(p.id),
                NativeDecision('Pause public profile', (key) async {
                  await sdk.p230(body: P230Body(scope), key: key);
                }, widget.done),
              ] else if (['DRAFT', 'PAUSED'].contains(p.state)) ...[
                CheckboxListTile(
                  value: consent,
                  onChanged: (v) => setState(() => consent = v ?? false),
                  title: const Text(
                    'I consent to listing this profile and published services in the public directory.',
                  ),
                ),
                if (consent)
                  NativeDecision('Publish profile', (key) async {
                    await sdk.p231(
                      key: key,
                      body: P231Body({
                        ...scope,
                        'consent': true,
                        'version': p.version,
                      }),
                    );
                  }, widget.done),
              ],
            ],
          ],
        ),
      ),
    ],
  );
}

class _ProfileEditor extends StatefulWidget {
  const _ProfileEditor(
    this.sdk,
    this.scope,
    this.profile,
    this.name,
    this.done,
  );
  final ManagerClient sdk;
  final Json scope;
  final P228Result? profile;
  final String name;
  final VoidCallback done;
  @override
  State<_ProfileEditor> createState() => _ProfileEditorState();
}

class _ProfileEditorState extends State<_ProfileEditor> {
  late String name = widget.profile?.display_name ?? widget.name,
      bio = widget.profile?.bio ?? '',
      languages = widget.profile?.languages?.join(', ') ?? '';
  @override
  Widget build(BuildContext context) => Column(
    children: [
      TextFormField(
        initialValue: name,
        onChanged: (s) => name = s.trim(),
        maxLength: 120,
        decoration: const InputDecoration(labelText: 'Public name'),
      ),
      TextFormField(
        initialValue: bio,
        onChanged: (s) => bio = s.trim(),
        maxLength: 2000,
        maxLines: 3,
        decoration: const InputDecoration(
          labelText: 'Professional introduction',
        ),
      ),
      TextFormField(
        initialValue: languages,
        onChanged: (s) => languages = s,
        decoration: const InputDecoration(
          labelText: 'Languages, separated by commas',
        ),
      ),
      NativeDecision('Save profile', (key) async {
        await widget.sdk.p229(
          key: key,
          body: P229Body({
            ...widget.scope,
            'version': ?widget.profile?.version,
            'display_name': name,
            'bio': bio,
            'languages': languages
                .split(',')
                .map((s) => s.trim())
                .where((v) => v.isNotEmpty)
                .toList(),
          }),
        );
      }, widget.done),
    ],
  );
}

class RateEditor extends StatefulWidget {
  const RateEditor(this.sdk, this.package, this.done, {this.book, super.key});
  final ManagerClient sdk;
  final P171ResultItemsItem? book;
  final String package;
  final VoidCallback done;
  @override
  State<RateEditor> createState() => _RateState();
}

class _RateState extends State<RateEditor> {
  String method = 'FIXED_PER_UNIT', cycle = 'MONTHLY';
  late String currency = widget.book?.currency ?? 'NGN';
  final input = <String, String>{};
  int rev = 0;
  P174Result? quote;
  Json? viewed;
  final controllers = <String, TextEditingController>{};

  @override
  void dispose() {
    for (final controller in controllers.values) {
      controller.dispose();
    }
    super.dispose();
  }

  void invalidate() {
    setState(() {
      rev++;
      quote = null;
      viewed = null;
    });
  }

  Widget field(String key, String text) => TextFormField(
    key: ValueKey(key),
    controller: controllers.putIfAbsent(key, () {
      final controller = TextEditingController();
      controller.addListener(() {
        final value = controller.text.trim();
        if (input[key] == value) return;
        input[key] = value;
        invalidate();
      });
      return controller;
    }),
    decoration: InputDecoration(labelText: text),
  );

  Json rule() {
    int fee(String k) => inputMinor(input[k] ?? '', currency);
    final n = int.tryParse(input['count'] ?? '') ?? 0;
    final data = <String, dynamic>{
      'currency': currency,
      'model': method,
      'interval': method == 'ONE_OFF' ? 'ONE_TIME' : cycle,
    };
    switch (method) {
      case 'VOLUME':
        data.addAll({
          'mode': 'MARGINAL',
          'tiers': [
            {'from': 1, 'to': n, 'amount_minor': fee('fee')},
            {'from': n + 1, 'amount_minor': fee('next')},
          ],
        });
      case 'PORTFOLIO_BUNDLE':
        data['bundle'] = {
          'amount_minor': fee('fee'),
          'included_units': n,
          'overflow': 'PER_UNIT',
          'overflow_unit_minor': fee('next'),
        };
      case 'PERCENTAGE':
        data['percent'] = {
          'basis': 'VERIFIED_COLLECTED_RENT',
          'basis_points': int.tryParse(input['points'] ?? '') ?? 0,
        };
      default:
        data['unit_amount_minor'] = fee('fee');
    }
    return data;
  }

  @override
  Widget build(BuildContext context) {
    final b = widget.book;
    final path = {'price_book_id': b?.id};
    final reviewed = viewed;
    return ExpansionTile(
      title: Text(b == null ? 'New price book' : 'Revise price'),
      children: [
        if (b == null) ...[
          field('region', 'Region code'),
          TextFormField(
            initialValue: currency,
            onChanged: (v) {
              currency = v.trim().toUpperCase();
              invalidate();
            },
            decoration: const InputDecoration(labelText: 'Currency'),
          ),
        ],
        DropdownButtonFormField<String>(
          initialValue: method,
          isExpanded: true,
          decoration: const InputDecoration(labelText: 'Pricing method'),
          items: [
            for (final k in [
              'FIXED_PER_UNIT',
              'WHOLE_PROPERTY',
              'ONE_OFF',
              'PERCENTAGE',
              'VOLUME',
              'PORTFOLIO_BUNDLE',
            ])
              DropdownMenuItem(value: k, child: Text(title(k))),
          ],
          onChanged: (v) => setState(() {
            method = v!;
            invalidate();
          }),
        ),
        if (method != 'ONE_OFF')
          DropdownButtonFormField<String>(
            initialValue: cycle,
            decoration: const InputDecoration(labelText: 'Billing cycle'),
            items: [
              for (final k in ['MONTHLY', 'QUARTERLY', 'ANNUAL'])
                DropdownMenuItem(value: k, child: Text(title(k))),
            ],
            onChanged: (v) => setState(() {
              cycle = v!;
              invalidate();
            }),
          ),
        if (method == 'PERCENTAGE')
          field('points', 'Collected rent · basis points')
        else
          field('fee', 'Fee in selected currency'),
        if (['VOLUME', 'PORTFOLIO_BUNDLE'].contains(method)) ...[
          field(
            'count',
            method == 'VOLUME' ? 'Last unit of first tier' : 'Included units',
          ),
          field('next', 'Each extra unit'),
        ],
        NativeDecision(
          b == null ? 'Save price' : 'Preview revision',
          (key) async {
            final body = {'rule': rule()};
            if (b == null) {
              await widget.sdk.p172(
                key: key,
                body: P172Body({
                  ...body,
                  'region_code': input['region'],
                  'package_id': widget.package,
                }),
              );
              return;
            }
            final generation = rev;
            final r = await widget.sdk.p174(
              key: key,
              path: P174Path(path),
              body: P174Body(body),
            );
            if (mounted && generation == rev) {
              setState(() {
                quote = r;
                viewed = body;
              });
            }
          },
          b == null ? widget.done : () {},
          key: ValueKey(rev),
        ),
        if (quote != null && reviewed != null) ...[
          for (final problem in quote!.problems ?? []) Text(problem.message),
          for (final p in quote!.points ?? [])
            ListTile(
              title: Text('${p.units} units'),
              subtitle: Text(minorAmount(p.gross_minor, currency)),
            ),
          if (quote!.valid) ...[
            const Text(
              'Replaces the current draft. Taxes and add-ons are not carried forward.',
            ),
            NativeDecision(
              'Save new price version',
              (key) async {
                if (reviewed != viewed ||
                    jsonEncode(reviewed['rule']) != jsonEncode(rule())) {
                  throw const GatewayError(409, 'PREVIEW_REQUIRED');
                }
                await widget.sdk.p177(
                  key: key,
                  path: P177Path(path),
                  body: P177Body(reviewed),
                );
              },
              widget.done,
              key: ValueKey('save.$rev'),
            ),
          ],
        ],
      ],
    );
  }
}
