part of 'main.dart';

typedef Lesson = ({String key, int tab, String name, String text});
List<Lesson> guideLessons(String account, FirmScope? scope) {
  final staff = account == 'STAFF', firm = scope != null;
  bool can(String c) => scope?.can(c) ?? !staff;
  final steps = <Lesson>[];
  void add(String key, int tab, String name, String text) =>
      steps.add((key: key, tab: tab, name: name, text: text));
  add(
    'welcome',
    0,
    'Get to know your workspace',
    staff
        ? 'Accept your invitation under More, then select your company and check your assignments.'
        : firm
        ? 'Use the workspace selector to switch between personal work and the selected firm.'
        : 'Review your account, then check what you can do under Portfolio. You can pause here at any time.',
  );
  add(
    'registration',
    4,
    'Review sign-in details',
    'Check your verified contact and account name. Use your Ownesto ID only to identify your account.',
  );
  add(
    'dashboard',
    0,
    'Read your day',
    'Tap a total to inspect its records. Check uncertain outcomes before repeating any work.',
  );
  if (!staff && !firm) {
    add(
      'verification',
      4,
      'Verify your identity',
      'Open identity verification. Supply only the requested evidence and check the review status.',
    );
  }
  if (account == 'COMPANY_REPRESENTATIVE' && !firm) {
    add(
      'firm',
      4,
      'Create your company',
      'Enter your registered business details under More, then switch to the new workspace.',
    );
  }
  if (firm && can('firm.manage')) {
    add(
      'kyb',
      4,
      'Confirm your business',
      'Open business verification. Check your registration evidence before submitting.',
    );
  }
  if (firm && can('staff.manage')) {
    add(
      'team',
      4,
      'Set up your team',
      'Under Company & staff, create branches and invite colleagues. Assign only the property access they need.',
    );
  }
  if (can('firm.manage') && can('catalogue.publish')) {
    add(
      'profile',
      4,
      'Describe your practice',
      'Save your professional background, service areas and languages.',
    );
    add(
      'services',
      4,
      'Publish a service',
      'Choose a service package and check the work included and excluded.',
    );
    add(
      'pricing',
      4,
      'Price your package',
      'Preview your price and confirm the currency, billing interval and taxes before publication.',
    );
    add(
      'publication',
      4,
      'Publish your profile',
      'Check the public preview and directory visibility after publication.',
    );
  }
  if (can('mandate.respond')) {
    add(
      'appointment',
      1,
      'Review an appointment',
      'Open Appointments and agreements. Compare the quote with the requested scope before responding.',
    );
    add(
      'agreement',
      1,
      'Read the agreement',
      'Check this version, duties, fees and termination terms before signing.',
    );
  }
  add(
    'mandate',
    1,
    'Confirm authority',
    'Wait for the owner or company to confirm a live mandate. Refresh stale authority on the property.',
  );
  add(
    'portfolio',
    1,
    'Explore your portfolio',
    'Open an assignment and check its source and permissions. If you have no property yet, return after an appointment.',
  );
  add(
    'work',
    2,
    'Prepare for a visit',
    'Open a task and download it before leaving coverage. Check the due date and checklist version.',
  );
  if (can('inspection.perform')) {
    add(
      'inspection',
      2,
      'Record an inspection',
      'Start a visit and open its checklist online. Record your findings and evidence, then sync and review before submission.',
    );
  }
  if (can('maintenance.coordinate')) {
    add(
      'maintenance',
      1,
      'Request maintenance',
      'Open a live property and select Manage this property. Confirm the request in its history.',
    );
  }
  if (can('report.submit')) {
    add(
      'report',
      4,
      'Submit a report',
      'Check the period, source freshness and evidence. Verify that the report reached the submitted state.',
    );
  }
  if (can('finance.view')) {
    add(
      'earnings',
      4,
      'Understand earnings',
      'Under Fees & earnings, compare fees, commission and net earnings by currency.',
    );
    if (can('firm.manage')) {
      add(
        'payout',
        4,
        'Request eligible earnings',
        'Check the released amount and destination first. Verify the payout status before making another request.',
      );
    }
  }
  add(
    'inbox',
    3,
    'Check outcomes',
    'Read approval decisions and reconcile offline work. Keep the original receipt until confirmed.',
  );
  if (can('mandate.respond')) {
    add(
      'handover',
      1,
      'Return access',
      'Under Handovers, review keys, documents, balances and open tasks before confirming completion.',
    );
  }
  return steps;
}

Json guideChange(
  P269Result old,
  String step,
  String target,
  String status, {
  bool verified = false,
  bool skip = false,
  bool reset = false,
  bool? hints,
}) {
  List<String> update(List<String>? before, bool add, bool remove) => reset
      ? []
      : ({
          ...?before,
          if (add) step,
        }..removeWhere((v) => remove && v == step)).toList();
  return {
    'version': old.version,
    'revision': old.revision,
    'position': target,
    'status': status,
    'hints': hints ?? old.hints,
    'completed': update(old.completed, verified, skip),
    'modules': update(old.modules, verified, skip),
    'skipped': update(old.skipped, skip, verified),
  };
}

class GuideCard extends StatefulWidget {
  const GuideCard(
    this.sdk,
    this.me,
    this.scope,
    this.tab,
    this.force,
    this.go,
    this.active, {
    this.locate,
    super.key,
  });
  final ManagerClient sdk;
  final P142Result me;
  final FirmScope? scope;
  final int tab;
  final bool force;
  final ValueChanged<int> go;
  final ValueChanged<bool> active;
  final ValueChanged<Lesson>? locate;
  @override
  State<GuideCard> createState() => _GuideState();
}

class _GuideState extends State<GuideCard> {
  final destinations = ['Home', 'Portfolio', 'Work', 'Inbox', 'More'];
  String? get firm => widget.scope?.id;
  Json get scope => {'firm_id': ?firm};
  ManagerClient get sdk => widget.sdk;
  bool busy = false;
  String feedback = '';
  P269Result? saved;
  int reload = 0;
  Future<bool> verified(String step) async {
    switch (step) {
      case 'registration':
        final me = await sdk.p142();
        return me.id == widget.me.id &&
            me.status == 'ACTIVE' &&
            (me.email_verified_at != null || me.phone_verified_at != null);
      case 'verification':
      case 'kyb':
        return (await sdk.p262()).items.any(
          (v) =>
              v.firm_id == firm &&
              v.verification_type == (firm == null ? 'IDENTITY' : 'BUSINESS') &&
              v.status == 'VERIFIED' &&
              (v.expires_at == null ||
                  DateTime.parse(v.expires_at!).isAfter(DateTime.now())),
        );
      case 'firm':
        return (await sdk.p144()).items.any(inTerm);
      case 'team':
        return (await sdk.p095(
          path: P095Path(scope),
        )).items.any((p) => canAssignNow(p, widget.me.id, DateTime.now()));
      case 'profile':
      case 'publication':
        final profile = await sdk.p228(query: P228Query(scope));
        return profile.owner_id == (firm ?? widget.me.id) &&
            (step == 'profile' || profile.state == 'PUBLISHED');
      case 'services':
      case 'pricing':
        for (final p in (await sdk.p155(
          query: P155Query(scope),
        )).items.where((p) => p.state == 'PUBLISHED')) {
          if (step == 'services' ||
              (await sdk.p171(
                query: P171Query({'package_id': p.id}),
              )).items.any((b) => b.state == 'PUBLISHED')) {
            return true;
          }
        }
        return false;
      case 'appointment':
        return (await sdk.p013(
          query: P013Query({
            'manager_owner_id': firm ?? widget.me.id,
            'limit': 1,
            'view': 'WITH_AGREEMENT',
          }),
        )).items.any(
          (a) =>
              a.manager_owner_id == (firm ?? widget.me.id) &&
              a.agreement_id != null,
        );
      case 'agreement':
        return (await sdk.p002(
          query: P002Query({
            'manager_owner_id': firm ?? widget.me.id,
            'limit': 1,
            'view': 'ACTIVE',
          }),
        )).items.any((a) => a.firm_id == firm && a.state == 'ACTIVE');
      case 'portfolio':
      case 'mandate':
        for (int page = 0; ; page++) {
          final p = await sdk.p167(
            query: P167Query({
              ...scope,
              'offset': page * 100,
              'limit': 100,
              if (step == 'mandate') 'freshness': 'FRESH',
            }),
          );
          if (p.items.any((x) => x.firm_id == firm)) return true;
          if (!p.has_more || !mounted) return false;
        }
      case 'work':
      case 'inspection':
        for (int page = 0; ; page++) {
          final p = await sdk.p074(
            query: P074Query({
              ...scope,
              'assigned': 'me',
              'limit': 100,
              'offset': page * 100,
              if (step == 'inspection') 'state': 'COMPLETED',
            }),
          );
          if (p.items.any(
            (t) =>
                t.firm_id == firm &&
                t.assignee_id == widget.me.id &&
                (step == 'work'
                    ? t.started_at != null
                    : t.kind == 'INSPECTION' && t.completed_at != null),
          )) {
            return true;
          }
          if (!p.has_more || !mounted) return false;
        }
      case 'maintenance':
        return (await sdk.p058(
          query: P058Query({
            ...scope,
            if (firm == null) 'workspace': 'PERSONAL',
            'view': 'SUMMARY',
            'action': 'MAINTENANCE_CREATE',
            'outcome': 'COMMITTED',
            'limit': 1,
          }),
        )).items.any(
          (c) =>
              c.firm_id == firm &&
              c.actor_account_id == widget.me.id &&
              c.action == 'MAINTENANCE_CREATE' &&
              c.state == 'COMMITTED',
        );
      case 'report':
        for (int page = 0; ; page++) {
          final reports = await sdk.p239(
            query: P239Query({...scope, 'limit': 100, 'offset': page * 100}),
          );
          if (reports.items.any(
            (r) => r.submitted_at != null && r.author_id == widget.me.id,
          )) {
            return true;
          }
          if (!reports.has_more || reports.items.isEmpty || !mounted) {
            return false;
          }
        }
      case 'earnings':
        return (await sdk.p068(query: P068Query(scope))).fees.isNotEmpty;
      case 'payout':
        return (await sdk.p164(query: P164Query(scope))).items.isNotEmpty;
      case 'handover':
        for (final h in (await sdk.p108()).items.where(
          (x) => x.completed_at != null,
        )) {
          final a = await sdk.p003(
            path: P003Path({'agreement_id': h.agreement_id}),
          );
          if (a.firm_id == firm) return true;
        }
        return false;
      default:
        return false;
    }
  }

  @override
  Widget build(BuildContext context) => Load(
    key: ValueKey(reload),
    () => sdk.p269(query: P269Query({...scope, 'version': 1})),
    (read) {
      final g = (saved?.revision ?? -1) > read.revision ? saved! : read;
      if (!widget.force && (g.status != 'ACTIVE' || widget.tab != 0)) {
        return const SizedBox.shrink();
      }
      final steps = guideLessons(widget.me.account_type, widget.scope);
      final index = steps.indexWhere((s) => s.key == g.position);
      final i = index < 0 ? 0 : index, step = steps[i];
      final complete = g.completed ?? [], skipped = g.skipped ?? [];
      Future<void> move(
        int n, {
        String status = 'ACTIVE',
        bool skip = false,
        bool check = false,
        bool reset = false,
        bool? hints,
      }) async {
        if (busy) return;
        setState(() {
          busy = true;
          feedback = '';
        });
        try {
          if (check && !await verified(step.key)) {
            if (mounted) {
              setState(
                () => feedback =
                    'This step is not yet confirmed. You can continue and check back.',
              );
            }
            return;
          }
          if (!mounted) return;
          final state = await sdk.p270(
            query: P270Query(scope),
            body: P270Body(
              guideChange(
                g,
                step.key,
                steps[n].key,
                status,
                verified: check,
                skip: skip,
                reset: reset,
                hints: hints,
              ),
            ),
            key: intent(),
          );
          if (!mounted) return;
          setState(() {
            saved = P269Result(state.data);
            if (check) feedback = 'Confirmed from your records.';
          });
          widget.active(status == 'ACTIVE');
          if (status == 'ACTIVE' && !check && hints == null) {
            widget.go(steps[n].tab);
          }
        } catch (e) {
          if (mounted) {
            setState(() {
              feedback = describe(e);
              if (e is GatewayError && e.status == 409) {
                saved = null;
                reload++;
              }
            });
          }
        } finally {
          if (mounted) setState(() => busy = false);
        }
      }

      return Card(
        child: Padding(
          padding: const EdgeInsets.all(14),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(
                'Guide · ${i + 1} of ${steps.length}',
                style: Theme.of(context).textTheme.labelLarge,
              ),
              Text(step.name, style: Theme.of(context).textTheme.titleMedium),
              if (g.hints) Text(step.text),
              if (feedback.isNotEmpty)
                Semantics(liveRegion: true, child: Text(feedback)),
              if (busy) const LinearProgressIndicator(),
              Wrap(
                spacing: 4,
                children: [
                  if (g.hints &&
                      widget.locate != null &&
                      step.tab == widget.tab)
                    TextButton.icon(
                      icon: const Icon(Icons.my_location),
                      label: const Text('Show me where'),
                      onPressed: busy ? null : () => widget.locate!(step),
                    ),
                  TextButton.icon(
                    icon: const Icon(Icons.help_outline),
                    label: const Text("Help centre"),
                    onPressed: busy
                        ? null
                        : () async {
                            final chosen = await Navigator.push<String>(
                              context,
                              MaterialPageRoute(
                                builder: (_) => GuideHelp(steps, widget.tab),
                              ),
                            );
                            if (!mounted || chosen == null) return;
                            final target = steps.indexWhere(
                              (s) => s.key == chosen,
                            );
                            if (target >= 0) await move(target);
                          },
                  ),
                  if (i > 0)
                    TextButton(
                      onPressed: () => move(i - 1),
                      child: const Text('Back'),
                    ),
                  if (step.tab != widget.tab)
                    TextButton(
                      onPressed: () => widget.go(step.tab),
                      child: Text('Open ${destinations[step.tab]}'),
                    ),
                  if (!['welcome', 'dashboard', 'inbox'].contains(step.key) &&
                      step.tab == widget.tab)
                    TextButton(
                      onPressed: () => move(i, check: true),
                      child: const Text('Check progress'),
                    ),
                  TextButton(
                    onPressed: () => i + 1 == steps.length
                        ? move(0, status: 'COMPLETE')
                        : move(i + 1),
                    child: Text(
                      i + 1 == steps.length ? 'Finish guide' : 'Next',
                    ),
                  ),
                  TextButton(
                    onPressed: () => move((i + 1) % steps.length, skip: true),
                    child: const Text('Skip step'),
                  ),
                  TextButton(
                    onPressed: () => move(i, status: 'DEFERRED'),
                    child: const Text('Remind me later'),
                  ),
                ],
              ),
              ExpansionTile(
                title: Text(
                  '${steps.where((s) => complete.contains(s.key)).length} verified · View checklist',
                ),
                children: [
                  for (final s in steps)
                    ListTile(
                      leading: Icon(
                        complete.contains(s.key)
                            ? Icons.check_circle
                            : skipped.contains(s.key)
                            ? Icons.skip_next
                            : Icons.circle_outlined,
                      ),
                      title: Text(s.name),
                      subtitle: Text(destinations[s.tab]),
                      onTap: () => move(steps.indexOf(s)),
                    ),
                  SwitchListTile(
                    value: g.hints,
                    title: const Text('Show instructions'),
                    onChanged: (v) => move(i, hints: v),
                  ),
                  TextButton(
                    onPressed: () => move(i, status: 'EXITED'),
                    child: const Text('Skip tour'),
                  ),
                  NativeDecision(
                    'Reset guide progress',
                    (_) async => move(0, reset: true),
                    () {},
                  ),
                ],
              ),
            ],
          ),
        ),
      );
    },
  );
}
