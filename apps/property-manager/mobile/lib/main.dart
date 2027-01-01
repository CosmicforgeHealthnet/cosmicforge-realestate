import 'dart:async';
import 'dart:convert';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:intl/intl.dart';
import 'generated.dart';
import 'gateway.dart';
import 'media.dart';
import 'field_queue.dart';
import 'field_views.dart';

part 'links.dart';
part 'guide.dart';
part 'delivery.dart';
part 'help_articles.dart';
part 'help.dart';
part 'commands.dart';
part 'applicants.dart';
part 'tenants.dart';
part 'controls.dart';
part 'procurement.dart';
part 'mandates.dart';
part 'contracts.dart';
part 'dispatch.dart';
part 'custody.dart';
part 'practice.dart';
part 'coordination.dart';
part 'company.dart';
part 'staff.dart';
part 'dashboard.dart';
part 'activity.dart';
part 'finance.dart';
part 'performance.dart';
part 'security.dart';
part 'reports.dart';
part 'professionals.dart';
part 'engagement.dart';

void main() {
  WidgetsFlutterBinding.ensureInitialized();
  runApp(ManagerApp(gateway: Gateway()));
}

String title(String raw) {
  final s = raw.toLowerCase().replaceAll(RegExp(r'[_.]'), ' ');
  return s.isEmpty ? '' : s[0].toUpperCase() + s.substring(1);
}

String when(String raw) =>
    DateFormat.yMMMd().add_jm().format(DateTime.parse(raw).toLocal());
String describe(Object e) => e is GatewayError
    ? e.toString()
    : 'Unable to connect. Check your connection and try again.';
const forest = Color(0xff103f32),
    ivory = Color(0xfffaf7ee),
    gold = Color(0xffe7cb91);
ThemeData theme(bool dark) {
  final colors =
      ColorScheme.fromSeed(
        seedColor: forest,
        brightness: dark ? Brightness.dark : Brightness.light,
      ).copyWith(
        primary: dark ? gold : forest,
        onPrimary: dark ? forest : Colors.white,
        surface: dark ? const Color(0xff112d24) : Colors.white,
      );
  return ThemeData(
    fontFamily: 'DM',
    colorScheme: colors,
    scaffoldBackgroundColor: dark ? const Color(0xff091d17) : ivory,
    inputDecorationTheme: const InputDecorationTheme(
      border: OutlineInputBorder(
        borderRadius: BorderRadius.all(Radius.circular(14)),
      ),
    ),
    filledButtonTheme: FilledButtonThemeData(
      style: FilledButton.styleFrom(
        minimumSize: const Size(48, 52),
        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(14)),
      ),
    ),
    cardTheme: CardThemeData(
      color: colors.surface,
      elevation: 0,
      margin: const EdgeInsets.only(bottom: 12),
      shape: RoundedRectangleBorder(
        borderRadius: BorderRadius.circular(18),
        side: BorderSide(color: colors.outlineVariant),
      ),
    ),
  );
}

class ManagerApp extends StatefulWidget {
  const ManagerApp({super.key, required this.gateway});
  final Gateway gateway;
  @override
  State<ManagerApp> createState() => _ManagerState();
}

class _ManagerState extends State<ManagerApp> {
  late final g = widget.gateway;
  bool loading = true;
  String? error;
  P142Result? me;
  final navigator = GlobalKey<NavigatorState>();
  @override
  void initState() {
    super.initState();
    g.expired.addListener(expire);
    restore();
  }

  void expire() {
    if (mounted && g.expired.value) {
      navigator.currentState?.popUntil((r) => r.isFirst);
      setState(() {
        me = null;
        loading = false;
        error = null;
      });
    }
  }

  @override
  void dispose() {
    g.expired.removeListener(expire);
    super.dispose();
  }

  Future<void> restore() async {
    setState(() {
      error = null;
      loading = true;
    });
    try {
      if (await g.restore()) {
        final user = await g.sdk.p142();
        if (user.status != 'ACTIVE') {
          await g.clear();
          return;
        }
        if (mounted) setState(() => me = user);
      }
    } catch (e) {
      if (mounted && !g.expired.value) setState(() => error = describe(e));
    } finally {
      if (mounted) setState(() => loading = false);
    }
  }

  @override
  Widget build(BuildContext context) => MaterialApp(
    navigatorKey: navigator,
    debugShowCheckedModeBanner: false,
    title: 'Ownesto Manager',
    theme: theme(false),
    darkTheme: theme(true),
    home: loading
        ? const Scaffold(body: Center(child: CircularProgressIndicator()))
        : error != null
        ? Scaffold(body: SafeArea(child: Retry(error!, restore)))
        : me == null
        ? Entry(g, restore)
        : Workspace(g, me!, (v) => setState(() => me = v)),
  );
}

class Retry extends StatelessWidget {
  const Retry(this.message, this.retry, {super.key});
  final String message;
  final VoidCallback retry;
  @override
  Widget build(BuildContext context) => Center(
    child: Padding(
      padding: const EdgeInsets.all(24),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          Text(message),
          TextButton(onPressed: retry, child: const Text('Retry')),
        ],
      ),
    ),
  );
}

class Entry extends StatefulWidget {
  const Entry(this.g, this.ready, {super.key});
  final Gateway g;
  final VoidCallback ready;
  @override
  State<Entry> createState() => _EntryState();
}

class _EntryState extends State<Entry> {
  final contact = TextEditingController(),
      name = TextEditingController(),
      phone = TextEditingController(),
      invite = TextEditingController(),
      code = TextEditingController();
  String type = 'INDEPENDENT_MANAGER';
  bool register = false, busy = false;
  P034Result? challenge;
  String? error;
  Timer? timer;
  int left = 0;
  @override
  void dispose() {
    timer?.cancel();
    for (final c in [contact, name, phone, invite, code]) {
      c.dispose();
    }
    super.dispose();
  }

  Future<void> submit({bool resend = false}) async {
    if (busy) return;
    final sdk = widget.g.sdk;
    final value = contact.text.trim();
    setState(() {
      busy = true;
      error = null;
    });
    try {
      if (challenge != null && !resend) {
        if (code.text.length != 6) {
          setState(() => error = 'Enter all six digits before verifying.');
          return;
        }
        final t = await sdk.p035(
          body: P035Body({
            'challenge_id': challenge!.challenge_id,
            'code': code.text,
          }),
        );
        await widget.g.remember(t.data);
        if (register && type == 'STAFF' && staffLink(invite.text) != null) {
          widget.g.staffInvite = invite.text.trim();
        }
        if (mounted) widget.ready();
        return;
      }
      if (value.isEmpty ||
          register &&
              (name.text.trim().length < 2 ||
                  phone.text.isEmpty ||
                  type == 'STAFF' && invite.text.isEmpty)) {
        throw const GatewayError(400, 'INPUT');
      }
      final c = register
          ? P034Result(
              (await sdk.p039(
                body: P039Body({
                  'email': value,
                  'phone': phone.text.trim(),
                  'display_name': name.text.trim(),
                  'account_type': type,
                  if (type == 'STAFF')
                    'invitation_token':
                        staffLink(invite.text)?.token ?? invite.text.trim(),
                }),
              )).data,
            )
          : await sdk.p034(
              body: P034Body({
                if (value.contains('@')) 'email': value else 'phone': value,
              }),
            );
      if (!mounted) return;
      timer?.cancel();
      setState(() {
        challenge = c;
        left = c.resend_after_seconds;
        code.clear();
      });
      timer = Timer.periodic(const Duration(seconds: 1), (t) {
        if (left <= 1) t.cancel();
        if (mounted && left > 0) setState(() => left--);
      });
    } catch (e) {
      if (mounted) {
        setState(
          () => error = challenge == null
              ? describe(e)
              : 'Could not verify the code. Check it or request another.',
        );
      }
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final otp = challenge != null;
    return Scaffold(
      body: SafeArea(
        child: Center(
          child: SingleChildScrollView(
            padding: const EdgeInsets.all(24),
            child: ConstrainedBox(
              constraints: const BoxConstraints(maxWidth: 440),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                spacing: 18,
                children: [
                  Align(
                    alignment: Alignment.centerLeft,
                    child: Image.asset(
                      'assets/mark.png',
                      width: 64,
                      semanticLabel: 'Ownesto',
                    ),
                  ),
                  const Text(
                    'OWNESTO   /   PROPERTY MANAGER',
                    style: TextStyle(
                      fontWeight: FontWeight.bold,
                      letterSpacing: 1.5,
                      fontSize: 12,
                    ),
                  ),
                  Text(
                    otp
                        ? 'Check your messages'
                        : register
                        ? 'Create an account'
                        : 'Welcome back',
                    style: const TextStyle(
                      fontFamily: 'Fraunces',
                      fontSize: 34,
                    ),
                  ),
                  Text(
                    otp
                        ? 'Enter the six-digit code if you received one. It expires at ${when(challenge!.expires_at)}.'
                        : register
                        ? 'Use your own contact details.'
                        : 'Sign in with a one-time code to manage your workday.',
                  ),
                  if (!otp) ...[
                    if (register) ...[
                      DropdownButtonFormField<String>(
                        initialValue: type,
                        isExpanded: true,
                        items: const [
                          DropdownMenuItem(
                            value: 'INDEPENDENT_MANAGER',
                            child: Text('Independent manager'),
                          ),
                          DropdownMenuItem(
                            value: 'COMPANY_REPRESENTATIVE',
                            child: Text('Company representative'),
                          ),
                          DropdownMenuItem(
                            value: 'STAFF',
                            child: Text('Invited employee'),
                          ),
                        ],
                        onChanged: (v) => setState(() => type = v!),
                      ),
                      if (type == 'STAFF')
                        TextField(
                          controller: invite,
                          obscureText: true,
                          enableSuggestions: false,
                          autocorrect: false,
                          decoration: const InputDecoration(
                            labelText: 'Invitation token',
                            helperText:
                                'Paste the link or token from your email.',
                          ),
                        ),
                      TextField(
                        controller: name,
                        decoration: const InputDecoration(
                          labelText: 'Full name',
                        ),
                        autofillHints: const [AutofillHints.name],
                      ),
                      TextField(
                        controller: phone,
                        decoration: const InputDecoration(
                          labelText: 'Phone with country code',
                        ),
                        keyboardType: TextInputType.phone,
                      ),
                    ],
                    TextField(
                      key: const ValueKey('entry-contact'),
                      controller: contact,
                      decoration: InputDecoration(
                        labelText: register
                            ? 'Email'
                            : 'Email or verified phone',
                      ),
                      autofillHints: const [AutofillHints.username],
                      keyboardType: TextInputType.emailAddress,
                      onSubmitted: (_) => submit(),
                    ),
                  ] else
                    TextField(
                      key: const ValueKey('entry-code'),
                      controller: code,
                      autofocus: true,
                      keyboardType: TextInputType.number,
                      inputFormatters: [
                        FilteringTextInputFormatter.digitsOnly,
                        LengthLimitingTextInputFormatter(6),
                      ],
                      autofillHints: const [AutofillHints.oneTimeCode],
                      decoration: const InputDecoration(
                        labelText: 'Verification code',
                      ),
                      onSubmitted: (_) => submit(),
                    ),
                  if (error != null)
                    Semantics(
                      liveRegion: true,
                      child: Text(
                        error!,
                        style: TextStyle(
                          color: Theme.of(context).colorScheme.error,
                        ),
                      ),
                    ),
                  FilledButton(
                    onPressed: busy ? null : () => submit(),
                    child: Text(
                      busy
                          ? 'Please wait…'
                          : otp
                          ? 'Verify code'
                          : 'Send code',
                    ),
                  ),
                  if (otp)
                    TextButton(
                      onPressed: busy || left > 0
                          ? null
                          : () => submit(resend: true),
                      child: Text(
                        left > 0 ? 'Resend in ${left}s' : 'Resend code',
                      ),
                    ),
                  TextButton(
                    onPressed: busy
                        ? null
                        : () => setState(() {
                            if (otp) {
                              challenge = null;
                              code.clear();
                            } else {
                              register = !register;
                            }
                            error = null;
                          }),
                    child: Text(
                      otp
                          ? 'Change details'
                          : register
                          ? 'Already registered? Sign in'
                          : 'Create a manager account',
                    ),
                  ),
                  if (!register && challenge == null)
                    TextButton(
                      onPressed: busy
                          ? null
                          : () => Navigator.of(context).push(
                              MaterialPageRoute<void>(
                                builder: (_) => RecoveryScreen(widget.g),
                              ),
                            ),
                      child: const Text('Lost access to your contact details?'),
                    ),
                ],
              ),
            ),
          ),
        ),
      ),
    );
  }
}

class Workspace extends StatefulWidget {
  const Workspace(this.g, this.me, this.updated, {super.key});
  final ValueChanged<P142Result> updated;
  final Gateway g;
  final P142Result me;
  @override
  State<Workspace> createState() => _WorkspaceState();
}

bool matchesRefresh(P167ResultItemsItem item, P168Result reply) =>
    reply.verified &&
    reply.mandate_id == item.mandate_id &&
    reply.mandate_source == item.mandate_source &&
    ['ACTIVE', 'EXPIRING'].contains(reply.source_state);

class _WorkspaceState extends State<Workspace> with WidgetsBindingObserver {
  late final FieldQueue visits = FieldQueue(widget.g, widget.me.id);
  String? firm;
  int tab = 0;
  int portfolioPage = 0;
  final _unconfirmed = <String>{};
  final _checking = <String>{};
  String _assignment(P167ResultItemsItem x) =>
      '${x.mandate_source}/${x.mandate_id}';
  bool _available(P167ResultItemsItem x) =>
      x.freshness == 'FRESH' &&
      !_unconfirmed.contains(_assignment(x)) &&
      !_checking.contains(_assignment(x));
  Future<void> _refreshAssignment(P167ResultItemsItem x) async {
    final id = _assignment(x);
    if (_checking.contains(id)) return;
    setState(() => _checking.add(id));
    var confirmed = false;
    try {
      final r = await widget.g.sdk.p168(
        key: intent(),
        path: P168Path({
          'mandate_source': x.mandate_source,
          'mandate_id': x.mandate_id,
        }),
      );
      confirmed = matchesRefresh(x, r);
    } catch (_) {
      // A transport failure provides no proof of current authority.
    }
    if (!mounted) return;
    setState(() {
      _checking.remove(id);
      if (confirmed) {
        _unconfirmed.remove(id);
        epoch++;
      } else {
        _unconfirmed.add(id);
      }
    });
    if (confirmed) {
      ScaffoldMessenger.of(
        context,
      ).showSnackBar(const SnackBar(content: Text('Authority confirmed')));
    }
  }

  DateTime? visitStart;
  final visitPages = <String>[];
  DateTime get firstDay => DateUtils.dateOnly(visitStart ?? DateTime.now());
  DateTime get afterWeek =>
      DateTime(firstDay.year, firstDay.month, firstDay.day + 7);
  Future<void> chooseVisitWeek() async {
    final before = firm;
    final date = await showDatePicker(
      context: context,
      initialDate: firstDay,
      firstDate: DateTime(1900),
      lastDate: DateTime(2200),
      helpText: 'Show a week starting on',
    );
    if (!mounted || before != firm || date == null) return;
    setState(() {
      visitStart = date;
      visitPages.clear();
    });
  }

  String propertySearch = '';
  int epoch = 0;
  String filter = '';
  bool replay = false;
  final _list = ScrollController();
  final _marker = GlobalKey();
  Lesson? looking;
  bool here(List<String> steps) =>
      looking != null && looking!.tab == tab && steps.contains(looking!.key);
  void returnToGuide() {
    setState(() => looking = null);
    if (_list.hasClients) _list.jumpTo(0);
  }

  Widget pointer() => Card(
    key: _marker,
    color: Theme.of(context).colorScheme.secondaryContainer,
    child: Padding(
      padding: const EdgeInsets.all(14),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Semantics(
            liveRegion: true,
            child: Text(
              looking!.name,
              style: Theme.of(context).textTheme.titleMedium,
            ),
          ),
          Text(looking!.text),
          TextButton.icon(
            onPressed: returnToGuide,
            icon: const Icon(Icons.arrow_upward),
            label: const Text('Back to guide'),
          ),
        ],
      ),
    ),
  );
  Future<void> locate(Lesson step) async {
    setState(() => looking = step);
    final duration = MediaQuery.disableAnimationsOf(context)
        ? Duration.zero
        : const Duration(milliseconds: 230);
    // Off-screen ListView children are lazy. Advance one viewport until the anchor mounts.
    for (var i = 0; i < 32; i++) {
      await WidgetsBinding.instance.endOfFrame;
      if (!mounted || looking != step || !_list.hasClients) return;
      final target = _marker.currentContext;
      if (target != null && target.mounted) {
        await Scrollable.ensureVisible(
          target,
          duration: duration,
          alignment: 0.03,
        );
        return;
      }
      final p = _list.position;
      final next = (p.pixels + p.viewportDimension * 0.8).clamp(
        0.0,
        p.maxScrollExtent,
      );
      if (next <= p.pixels) break;
      _list.jumpTo(next);
    }
    if (!mounted || looking != step) return;
    returnToGuide();
    ScaffoldMessenger.of(context).showSnackBar(
      const SnackBar(
        content: Text('This section is unavailable in the current workspace.'),
      ),
    );
  }

  static const names = ['Home', 'Portfolio', 'Work', 'Inbox', 'More'];
  static const icons = [
    Icons.home_outlined,
    Icons.apartment,
    Icons.assignment_outlined,
    Icons.inbox_outlined,
    Icons.menu,
  ];
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    unawaited(visits.restore());
  }

  @override
  void dispose() {
    _list.dispose();
    visits.dispose();
    WidgetsBinding.instance.removeObserver(this);
    super.dispose();
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.resumed && mounted && !widget.g.picking) {
      if (firm == null) reload();
      if (visits.records.isNotEmpty) {
        unawaited(visits.sync(firm: firm));
      }
    }
  }

  void reload() => setState(() => epoch++);
  void go(int v, [String value = '']) => setState(() {
    looking = null;
    tab = v;
    filter = value;
    if (v == 1) {
      portfolioPage = 0;
      propertySearch = '';
    }
  });
  Future<void> logout() async {
    try {
      await widget.g.sdk.p032();
    } catch (_) {
      /* local sign out still required */
    } finally {
      await widget.g.clear();
    }
  }

  @override
  Widget build(BuildContext context) {
    final wide = MediaQuery.sizeOf(context).width >= 760;
    final g = widget.g;
    final sdk = g.sdk;
    if (firm != null) {
      return Material(
        child: Load(
          key: ValueKey('scope-$firm-$epoch'),
          () => readScope(sdk, firm!),
          (scope) {
            if (scope == null) {
              return Scaffold(
                body: SafeArea(
                  child: Center(
                    child: FilledButton(
                      onPressed: () => switchFirm(null),
                      child: const Text('Workspace unavailable · Return home'),
                    ),
                  ),
                ),
              );
            }
            return FirmWatch(scope, sdk, reload, content(wide, g, sdk, scope));
          },
        ),
      );
    }
    return content(wide, g, sdk, null);
  }

  void switchFirm(String? id) => setState(() {
    looking = null;
    firm = id;
    visitPages.clear();
    visitStart = null;
    propertySearch = '';
    portfolioPage = 0;
    epoch++;
    tab = 0;
    filter = '';
    replay = false;
  });
  Widget content(bool wide, Gateway g, ManagerClient sdk, FirmScope? scope) {
    final type = firm == null ? 'IDENTITY' : 'BUSINESS';
    final canVerify = firm == null
        ? widget.me.account_type != 'STAFF'
        : scope!.can('firm.manage');
    return Scaffold(
      appBar: AppBar(
        backgroundColor: forest,
        foregroundColor: ivory,
        surfaceTintColor: Colors.transparent,
        title: tab == 0
            ? Image.asset(
                'assets/wordmark.png',
                width: 116,
                semanticLabel: 'Ownesto Manager',
              )
            : Text(names[tab], maxLines: 1, overflow: TextOverflow.ellipsis),
        actions: [
          IconButton(
            onPressed: reload,
            tooltip: 'Refresh',
            icon: const Icon(Icons.refresh),
          ),
          IconButton(
            onPressed: () {
              replay = true;
              go(0);
              reload();
            },
            tooltip: 'Guide',
            icon: const Icon(Icons.help_outline),
          ),
        ],
      ),
      bottomNavigationBar: wide
          ? null
          : NavigationBar(
              selectedIndex: tab,
              onDestinationSelected: go,
              destinations: List.generate(
                5,
                (i) => NavigationDestination(
                  icon: Icon(icons[i]),
                  label: names[i],
                ),
              ),
            ),
      body: SafeArea(
        child: Row(
          children: [
            if (wide)
              NavigationRail(
                selectedIndex: tab,
                labelType: NavigationRailLabelType.all,
                onDestinationSelected: go,
                destinations: List.generate(
                  5,
                  (i) => NavigationRailDestination(
                    icon: Icon(icons[i]),
                    label: Text(names[i]),
                  ),
                ),
              ),
            Expanded(
              child: RefreshIndicator(
                onRefresh: () async {
                  reload();
                },
                child: ListView(
                  controller: _list,
                  key: ValueKey('$tab-$epoch-$filter'),
                  physics: const AlwaysScrollableScrollPhysics(),
                  padding: const EdgeInsets.all(18),
                  children: [
                    if (here(['welcome'])) pointer(),
                    if (tab == 0 || tab == 4)
                      WorkspacePicker(g, scope, switchFirm),
                    if (tab != 0 && replay)
                      GuideCard(
                        sdk,
                        widget.me,
                        scope,
                        tab,
                        replay,
                        (t) => go(t),
                        (v) => setState(() {
                          replay = v;
                          looking = null;
                        }),
                        locate: locate,
                      ),
                    if (tab == 0) ...[
                      if (g.staffInvite != null) JoinCompany(g, switchFirm),

                      Text(
                        'Today, ${widget.me.display_name.split(' ').first}',
                        style: const TextStyle(
                          fontSize: 32,
                          fontFamily: 'Fraunces',
                        ),
                      ),
                      Text(
                        firm == null ? 'All visible work' : 'Company workspace',
                      ),
                      const SizedBox(height: 18),
                      GuideCard(
                        sdk,
                        widget.me,
                        scope,
                        tab,
                        replay,
                        (t) => go(t),
                        (v) => setState(() {
                          replay = v;
                          looking = null;
                        }),
                        locate: locate,
                      ),
                      if (here(["dashboard"])) pointer(),
                      Load(
                        key: ValueKey(
                          'visits-$firm-$firstDay-${visitPages.lastOrNull}',
                        ),
                        () => sdk.p056(
                          query: P056Query({
                            'firm_id': ?firm,
                            'from': firstDay.toUtc().toIso8601String(),
                            'to': afterWeek.toUtc().toIso8601String(),
                            'calendar_limit': 12,
                            'calendar_after': ?visitPages.lastOrNull,
                          }),
                        ),
                        (a) => Column(
                          crossAxisAlignment: CrossAxisAlignment.stretch,
                          children: [
                            if (a.commands.unknown_outcome > 0)
                              Card(
                                child: ListTile(
                                  leading: const Icon(Icons.warning_amber),
                                  title: Text(
                                    '${a.commands.unknown_outcome} awaiting confirmation',
                                  ),
                                  onTap: () => go(3, 'pending'),
                                ),
                              ),
                            ManagerTotals(a, go),
                            _DashboardSections(
                              sdk,
                              firm,
                              scope?.can('finance.view') ??
                                  widget.me.account_type != 'STAFF',
                              (prefs) => {
                                if (a.mandates.total > 0)
                                  "MANDATES": Card(
                                    child: ExpansionTile(
                                      title: const Text('Mandate health'),
                                      children: [
                                        const Padding(
                                          padding: EdgeInsets.symmetric(
                                            horizontal: 16,
                                          ),
                                          child: Text(
                                            'Freshness reflects the last source check. Opening a record checks your current authority.',
                                          ),
                                        ),
                                        for (final item in [
                                          ('Fresh', a.mandates.fresh, 'FRESH'),
                                          ('Stale', a.mandates.stale, 'STALE'),
                                          (
                                            'Not live',
                                            a.mandates.not_live,
                                            'NOT_LIVE',
                                          ),
                                        ])
                                          ListTile(
                                            title: Text(item.$1),
                                            subtitle: LinearProgressIndicator(
                                              value: item.$2 / a.mandates.total,
                                              semanticsLabel:
                                                  '${item.$1}, ${item.$2} of ${a.mandates.total}',
                                            ),
                                            trailing: Text('${item.$2}'),
                                            onTap: () => go(1, item.$3),
                                          ),
                                      ],
                                    ),
                                  ),
                                'SCHEDULE': Card(
                                  child: Padding(
                                    padding: const EdgeInsets.fromLTRB(
                                      16,
                                      12,
                                      16,
                                      16,
                                    ),
                                    child: Column(
                                      crossAxisAlignment:
                                          CrossAxisAlignment.stretch,
                                      children: [
                                        Row(
                                          children: [
                                            Icon(
                                              Icons.event_outlined,
                                              size: 22,
                                              color: Theme.of(
                                                context,
                                              ).colorScheme.primary,
                                            ),
                                            const SizedBox(width: 8),
                                            Expanded(
                                              child: Text(
                                                'Schedule',
                                                style: Theme.of(
                                                  context,
                                                ).textTheme.titleLarge,
                                              ),
                                            ),
                                            IconButton(
                                              onPressed: () => go(2),
                                              tooltip: 'Open work',
                                              icon: const Icon(
                                                Icons.arrow_forward,
                                              ),
                                            ),
                                          ],
                                        ),
                                        Wrap(
                                          crossAxisAlignment:
                                              WrapCrossAlignment.center,
                                          children: [
                                            TextButton.icon(
                                              icon: const Icon(
                                                Icons.date_range_outlined,
                                              ),
                                              label: Text(
                                                '${DateFormat.MMMd().format(firstDay)} – ${DateFormat.yMMMd().format(DateTime(afterWeek.year, afterWeek.month, afterWeek.day - 1))}',
                                              ),
                                              onPressed: chooseVisitWeek,
                                            ),
                                            if (visitStart != null)
                                              TextButton(
                                                onPressed: () => setState(() {
                                                  visitStart = null;
                                                  visitPages.clear();
                                                }),
                                                child: const Text('Today'),
                                              ),
                                          ],
                                        ),
                                        if (a.calendar.isEmpty)
                                          const Text(
                                            'No visits in the current window.',
                                          ),
                                        for (final t in a.calendar)
                                          ListTile(
                                            contentPadding: EdgeInsets.zero,
                                            title: Text(t.title),
                                            subtitle: Text(
                                              '${when(t.scheduled_start)} · ${title(t.state)}',
                                            ),
                                            onTap: () => task(t.task_id, scope),
                                          ),
                                        if (visitPages.isNotEmpty ||
                                            a.calendar_next != null)
                                          Wrap(
                                            crossAxisAlignment:
                                                WrapCrossAlignment.center,
                                            children: [
                                              IconButton(
                                                tooltip: 'Earlier visits',
                                                onPressed: visitPages.isEmpty
                                                    ? null
                                                    : () => setState(() {
                                                        visitPages.removeLast();
                                                      }),
                                                icon: const Icon(
                                                  Icons.chevron_left,
                                                ),
                                              ),
                                              Text(
                                                'Page ${visitPages.length + 1}',
                                              ),
                                              IconButton(
                                                tooltip: 'Later visits',
                                                onPressed:
                                                    a.calendar_next == null
                                                    ? null
                                                    : () => setState(() {
                                                        visitStart = firstDay;
                                                        visitPages.add(
                                                          a.calendar_next!,
                                                        );
                                                      }),
                                                icon: const Icon(
                                                  Icons.chevron_right,
                                                ),
                                              ),
                                            ],
                                          ),
                                      ],
                                    ),
                                  ),
                                ),
                                'TASKS': Column(
                                  children: [
                                    if (a.data['activity'] is List &&
                                        a.activity.length >= 60)
                                      ActivityChart(
                                        a.activity,
                                        (v) => go(2, v),
                                        key: ValueKey('activity.$firm.$epoch'),
                                      ),
                                    _workCounts(
                                      'Tasks by state',
                                      a.tasks.by_state,
                                      (v) => go(2, v),
                                    ),
                                  ],
                                ),
                                'WORKLOAD': _workCounts(
                                  'Open work by assignee',
                                  {
                                    ...a.workload,
                                    if ((a.data['unassigned_open'] as int? ??
                                            0) >
                                        0)
                                      'unassigned': a.unassigned_open,
                                  },
                                  (v) => go(
                                    2,
                                    v == 'unassigned' ? v : 'member:$v',
                                  ),
                                  user: widget.me.id,
                                  names:
                                      a.data['workload_labels'] as Json? ??
                                      const {},
                                ),
                                'PERFORMANCE': PerformanceCard(
                                  sdk,
                                  firm ?? widget.me.id,
                                  firm,
                                  initialDays: prefs.days,
                                  initialCompare: prefs.compare,
                                  key: ValueKey(
                                    'metrics.$firm.$epoch.${prefs.revision}',
                                  ),
                                ),
                                'EARNINGS': Card(
                                  child: ExpansionTile(
                                    title: const Text('Net earnings'),
                                    children: [
                                      Load(
                                        () => sdk.p068(
                                          query: P068Query({'firm_id': ?firm}),
                                        ),
                                        (data) => records(
                                          data.fees.map(
                                            (fee) => ListTile(
                                              title: Text(title(fee.state)),
                                              subtitle: Text(
                                                minorAmount(
                                                  fee.net_minor,
                                                  fee.currency,
                                                ),
                                              ),
                                            ),
                                          ),
                                        ),
                                      ),
                                    ],
                                  ),
                                ),
                              },
                              key: ValueKey('layout.$firm.$epoch'),
                            ),
                            Text('Updated ${when(a.generated_at)}'),
                          ],
                        ),
                      ),
                    ],
                    if (here(['appointment', 'agreement', 'handover']))
                      pointer(),
                    if (tab == 1 &&
                        (scope?.can('mandate.respond') ??
                            widget.me.account_type != 'STAFF'))
                      ContractsPanel(
                        sdk,
                        widget.me.id,
                        firm,
                        reload,
                        key: ValueKey('agreements.$firm.$epoch'),
                      ),
                    if (here(['mandate', 'portfolio', 'maintenance']))
                      pointer(),
                    if (tab == 1 && firm == null) SourceOffers(sdk, reload),
                    if (tab == 1) ...[
                      TextFormField(
                        key: ValueKey('query.$firm.$propertySearch'),
                        initialValue: propertySearch,
                        maxLength: 36,
                        decoration: InputDecoration(
                          labelText: 'Property or mandate reference',
                          prefixIcon: const Icon(Icons.search),
                          suffixIcon: propertySearch.isEmpty
                              ? null
                              : IconButton(
                                  tooltip: 'Clear search',
                                  onPressed: () => setState(() {
                                    propertySearch = '';
                                    portfolioPage = 0;
                                  }),
                                  icon: const Icon(Icons.close),
                                ),
                        ),
                        textInputAction: TextInputAction.search,
                        onFieldSubmitted: (v) => setState(() {
                          propertySearch = v.trim();
                          portfolioPage = 0;
                        }),
                      ),
                      Wrap(
                        spacing: 6,
                        children: [
                          for (final v in ['', 'FRESH', 'STALE', 'NOT_LIVE'])
                            ChoiceChip(
                              label: Text(v.isEmpty ? 'All' : title(v)),
                              selected: filter == v,
                              onSelected: (_) => setState(() {
                                filter = v;
                                portfolioPage = 0;
                              }),
                            ),
                        ],
                      ),
                    ],
                    if (tab == 1)
                      Load(
                        key: ValueKey(
                          'portfolio.$firm.$filter.$propertySearch.$portfolioPage.$epoch',
                        ),
                        () => sdk.p167(
                          query: P167Query({
                            'firm_id': ?firm,
                            'limit': 20,
                            'offset': portfolioPage * 20,
                            if (filter.isNotEmpty) 'freshness': filter,
                            if (propertySearch.isNotEmpty) 'q': propertySearch,
                          }),
                        ),
                        (p) => Column(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: [
                            Text('${p.total} mandates'),
                            _Pages(
                              portfolioPage,
                              p.has_more,
                              (index) => setState(() => portfolioPage = index),
                            ),
                            for (final x in p.items)
                              Card(
                                key: ValueKey(_assignment(x)),
                                child: ExpansionTile(
                                  title: Text(
                                    '${title(x.mandate_source)} · ${x.property_id.substring(28)}',
                                  ),
                                  subtitle: Text(
                                    '${title(x.source_state)} · ${_unconfirmed.contains(_assignment(x)) ? 'Unconfirmed' : title(x.freshness)}',
                                  ),
                                  children: [
                                    ListTile(
                                      title: SelectableText(x.property_id),
                                      subtitle: Text(
                                        'Last check ${when(x.last_synced_at)}\n${x.open_tasks} open tasks',
                                      ),
                                    ),
                                    if (_available(x))
                                      for (final c
                                          in x.capabilities ?? <String>[])
                                        ListTile(title: Text(title(c))),
                                    if (_available(x) &&
                                        (x.capabilities?.contains(
                                              'professionals.appoint',
                                            ) ??
                                            false))
                                      ProfessionalPanel(
                                        g,
                                        x,
                                        widget.me.display_name,
                                      ),
                                    if (_available(x) &&
                                        x.firm_id == firm &&
                                        (firm != null ||
                                            widget.me.account_type != 'STAFF'))
                                      PlanVisit(
                                        sdk,
                                        x,
                                        widget.me.id,
                                        scope,
                                        reload,
                                        key: ValueKey('plan.${x.mandate_id}'),
                                      ),
                                    if (_available(x))
                                      PropertyWork(
                                        g,
                                        widget.me.id,
                                        x,
                                        key: ValueKey(x.mandate_id),
                                      ),
                                    if (_available(x))
                                      CustodyPanel(
                                        g,
                                        x,
                                        widget.me.id,
                                        reload,
                                        key: ValueKey('safety.${x.mandate_id}'),
                                      ),
                                    if (_available(x) &&
                                        (scope == null ||
                                            scope.can('report.submit')))
                                      ConversationPanel(
                                        sdk,
                                        x,
                                        reload,
                                        key: ValueKey('meet.${x.mandate_id}'),
                                      ),
                                    if (_unconfirmed.contains(_assignment(x)))
                                      Semantics(
                                        liveRegion: true,
                                        child: const Text(
                                          'Authority unconfirmed. Actions are hidden. Check your connection and refresh, or contact the owner.',
                                        ),
                                      ),
                                    if (x.freshness != 'NOT_LIVE')
                                      TextButton(
                                        onPressed:
                                            _checking.contains(_assignment(x))
                                            ? null
                                            : () => _refreshAssignment(x),
                                        child: Text(
                                          _checking.contains(_assignment(x))
                                              ? 'Checking authority…'
                                              : 'Refresh authority',
                                        ),
                                      ),
                                  ],
                                ),
                              ),
                          ],
                        ),
                      ),
                    if (tab == 2 && canVerify)
                      ExpansionTile(
                        title: const Text('Inspection checklists'),
                        children: [
                          ChecklistEditor(sdk, firm, reload),
                          Load(
                            () => sdk.p114(),
                            (r) => records(
                              r.items
                                  .where(
                                    (t) => t.owner_id == (firm ?? widget.me.id),
                                  )
                                  .map(
                                    (t) => ChecklistEditor(
                                      sdk,
                                      firm,
                                      reload,
                                      previous: t,
                                      key: ValueKey(t.version_id),
                                    ),
                                  ),
                            ),
                          ),
                        ],
                      ),
                    if (here(['work', 'inspection'])) pointer(),
                    if (tab == 2) FieldDownloads(visits, reload, firm: firm),
                    if (tab == 2)
                      TaskPages(
                        sdk,
                        firm,
                        filter,
                        (id) => task(id, scope),
                        key: ValueKey('tasks.$firm.$epoch.$filter'),
                      ),
                    if (here(['inbox'])) pointer(),
                    if (tab == 3) ...[
                      if (filter == 'approvals' || filter.isEmpty)
                        Load(
                          () => sdk.p018(),
                          (p) => records(
                            p.items
                                .where(
                                  (x) => [
                                    'PENDING',
                                    'REQUESTED',
                                  ].contains(x.state),
                                )
                                .map(
                                  (x) => ListTile(
                                    title: Text(x.summary),
                                    subtitle: Text(title(x.state)),
                                  ),
                                ),
                          ),
                        ),
                      if (filter == 'pending' || filter.isEmpty)
                        ReceiptHistory(
                          sdk,
                          widget.me.id,
                          firm,
                          filter == "pending",
                          key: ValueKey("receipts.$firm.$epoch.$filter"),
                        ),
                      if (filter.isEmpty && firm == null)
                        TrustPanel(sdk, reload),
                      if (filter == 'sync' || filter.isEmpty)
                        _CursorPages<P235Result>(
                          (page) => sdk.p235(
                            query: P235Query({
                              ...page,
                              'state': 'OPEN',
                              if (firm != null) 'firm_id': firm,
                            }),
                          ),
                          (p) => records(
                            p.items.map(
                              (x) => ExpansionTile(
                                title: Text(
                                  '${title(x.operation)} · ${title(x.reason_code)}',
                                ),
                                subtitle: Text(
                                  'Recorded ${when(x.recorded_at)}',
                                ),
                                children: [
                                  SelectableText('Receipt · ${x.id}'),
                                  if (x.task_id != null)
                                    if (x.payload['payload']
                                        case final Map<String, dynamic>
                                            saved) ...[
                                      for (final key in [
                                        'result',
                                        'kind',
                                        'value',
                                        'note',
                                      ])
                                        if (saved[key] case final String value
                                            when value.trim().isNotEmpty)
                                          _fact(
                                            key == 'note'
                                                ? 'Field notes'
                                                : title(key),
                                            ['kind', 'result'].contains(key)
                                                ? title(value)
                                                : value,
                                          ),
                                    ],
                                  if (x.task_id != null)
                                    TextButton(
                                      onPressed: () => task(x.task_id!, scope),
                                      child: const Text('Review current task'),
                                    )
                                  else
                                    const Text(
                                      'Task details unavailable. Check your access.',
                                    ),
                                  const Text(
                                    'Review the task before closing this issue. This will not repeat the original work.',
                                  ),
                                  for (final choice in [
                                    'RESOLVED',
                                    'DISCARDED',
                                  ])
                                    _Reason(
                                      choice == 'RESOLVED'
                                          ? 'Mark resolved'
                                          : 'Discard local change',
                                      (note, key) => sdk.p236(
                                        key: key,
                                        path: P236Path({
                                          'reconciliation_id': x.id,
                                        }),
                                        body: P236Body({
                                          'note': note,
                                          'resolution': choice,
                                        }),
                                      ),
                                      reload,
                                    ),
                                ],
                              ),
                            ),
                          ),
                          (p) => p.next_cursor,
                          'issues',
                        ),
                      if (filter.isEmpty)
                        DeliveryHistory(
                          sdk,
                          go,
                          key: ValueKey((firm, epoch)),
                          can: (c) =>
                              scope?.can(c) ??
                              (widget.me.account_type != 'STAFF'),
                        ),
                    ],
                    if (here(['profile', 'services', 'pricing', 'publication']))
                      pointer(),
                    if (tab == 4) ...[
                      if (canVerify)
                        PracticePanel(
                          sdk,
                          firm,
                          widget.me.display_name,
                          reload,
                        ),
                      if (here(['registration'])) pointer(),
                      ListTile(
                        title: Text(widget.me.display_name),
                        subtitle: Text(widget.me.email),
                      ),
                      PersonalSettings(
                        sdk,
                        widget.me,
                        widget.updated,
                        key: ValueKey(widget.me.version),
                      ),
                      if (here(['firm', 'team'])) pointer(),
                      if (scope == null &&
                          widget.me.account_type == 'COMPANY_REPRESENTATIVE')
                        NewFirm(g, switchFirm),
                      if (scope == null) JoinCompany(g, switchFirm),
                      if (scope != null)
                        CompanyView(
                          g,
                          scope,
                          widget.me.id,
                          reload,
                          key: ValueKey("company.$firm.$epoch"),
                        ),
                      if (here(['earnings', 'payout'])) pointer(),
                      if (scope?.can('finance.view') ??
                          widget.me.account_type != 'STAFF')
                        FinancePanel(g, widget.me.id, firm, canVerify, reload),
                      if (here(['report'])) pointer(),
                      if (scope?.can('report.submit') ??
                          widget.me.account_type != 'STAFF')
                        ReportPanel(g, firm),
                      if (here(['verification', 'kyb'])) pointer(),
                      if (canVerify) const Text('Verification'),
                      if (canVerify)
                        Load(
                          () => sdk.p262(),
                          (p) => Column(
                            children: [
                              if (!p.items.any(
                                (r) =>
                                    r.firm_id == firm &&
                                    r.verification_type == type &&
                                    [
                                      'DRAFT',
                                      'VERIFIED',
                                      'SUBMITTED',
                                      'PROCESSING',
                                      'MANUAL_REVIEW',
                                    ].contains(r.status),
                              ))
                                NativeDecision(
                                  firm == null
                                      ? 'Open identity verification'
                                      : 'Open company verification',
                                  (key) async {
                                    await sdk.p263(
                                      key: key,
                                      body: P263Body({
                                        'firm_id': ?firm,
                                        'verification_type': type,
                                      }),
                                    );
                                  },
                                  reload,
                                ),
                              for (final x in p.items.where(
                                (x) => x.firm_id == firm,
                              ))
                                Card(
                                  child: ExpansionTile(
                                    title: Text(title(x.verification_type)),
                                    subtitle: Text(title(x.status)),
                                    children: [
                                      Load(
                                        () => sdk.p264(
                                          path: P264Path({'id': x.id}),
                                        ),
                                        (r) => Column(
                                          children: [
                                            Text(
                                              'Last checked ${when(r.last_synced_at)}',
                                            ),
                                            if (r.reason_code != null)
                                              Text(title(r.reason_code!)),
                                            if (r.verification_type == type &&
                                                r.status == 'DRAFT') ...[
                                              AttachProof(g, record: r),
                                              NativeDecision(
                                                'Submit verification',
                                                (key) async {
                                                  await sdk.p266(
                                                    path: P266Path({
                                                      'id': r.id,
                                                    }),
                                                    key: key,
                                                    body: P266Body({
                                                      'version': r.version,
                                                    }),
                                                  );
                                                },
                                                reload,
                                              ),
                                            ],
                                            TextButton(
                                              onPressed: reload,
                                              child: const Text('Check status'),
                                            ),
                                          ],
                                        ),
                                      ),
                                    ],
                                  ),
                                ),
                            ],
                          ),
                        ),
                      SecurityPanel(g, reload),
                      Connections(g),
                      const Text('Active sessions'),
                      _CursorPages<P253Result>(
                        (page) => sdk.p253(query: P253Query(page)),
                        (p) => records(
                          p.items.map(
                            (x) => Column(
                              children: [
                                ListTile(
                                  title: Text(
                                    x.current
                                        ? 'This session'
                                        : "${x.device?.name.isNotEmpty == true ? x.device!.name : 'Session'} · ${(x.device?.id ?? x.id).split('-').last}",
                                  ),
                                  subtitle: Text(
                                    'Expires ${when(x.expires_at)}',
                                  ),
                                ),
                                if (!x.current)
                                  NativeDecision('Revoke', (_) async {
                                    await sdk.p254(
                                      path: P254Path({'id': x.id}),
                                    );
                                  }, reload),
                              ],
                            ),
                          ),
                        ),
                        (d) => d.next_cursor,
                        'sessions',
                      ),
                      FilledButton(
                        onPressed: logout,
                        child: const Text('Sign out'),
                      ),
                    ],
                  ],
                ),
              ),
            ),
          ],
        ),
      ),
    );
  }

  Future<void> task(String id, FirmScope? scope) async {
    final sdk = widget.g.sdk;
    await Navigator.of(context).push(
      MaterialPageRoute<void>(
        builder: (context) => Scaffold(
          appBar: AppBar(title: const Text('Task details')),
          body: SafeArea(
            child: ListView(
              padding: const EdgeInsets.all(20),
              children: [
                Load(
                  () => sdk.p076(path: P076Path({'task_id': id})),
                  (t) => Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    spacing: 14,
                    children: [
                      Text(
                        t.title,
                        style: Theme.of(context).textTheme.headlineSmall,
                      ),
                      Text('${title(t.kind)} · ${title(t.state)}'),
                      Text(t.description),
                      FieldActions(
                        sdk,
                        t,
                        widget.me.id,
                        scope,
                        () => Navigator.of(context).pop(),
                      ),
                      if (t.assignee_id == widget.me.id &&
                          ['IN_PROGRESS', 'REWORK'].contains(t.state))
                        AttachProof(widget.g, task: t),
                      if (t.assignee_id == widget.me.id &&
                          t.state == 'IN_PROGRESS' &&
                          (t.kind != 'INSPECTION' ||
                              t.inspection?.finished_at != null))
                        NativeDecision('Submit for review', (key) async {
                          await sdk.p087(
                            path: P087Path({'task_id': t.id}),
                            key: key,
                            body: P087Body({'version': t.version}),
                          );
                        }, () => Navigator.pop(context)),
                      if (t.assignee_id == widget.me.id && t.firm_id != firm)
                        const Text(
                          'Open the assigned workspace to save this visit.',
                        ),
                      if (t.assignee_id == widget.me.id &&
                          t.firm_id == firm &&
                          [
                            'ASSIGNED',
                            'IN_PROGRESS',
                            'REWORK',
                          ].contains(t.state))
                        OutlinedButton.icon(
                          icon: const Icon(Icons.download_for_offline_outlined),
                          label: const Text('Save for offline work'),
                          onPressed: () async {
                            await visits.download(t, firm: firm);
                            if (context.mounted) {
                              ScaffoldMessenger.of(context).showSnackBar(
                                SnackBar(
                                  content: Text(
                                    visits.error ??
                                        (visits.records.containsKey(t.id)
                                            ? 'Saved on this device'
                                            : 'Try again once sync finishes'),
                                  ),
                                ),
                              );
                            }
                          },
                        ),
                      if (t.assignee_id == widget.me.id &&
                          ['IN_PROGRESS', 'REWORK'].contains(t.state) &&
                          t.kind == 'INSPECTION')
                        LiveInspection(sdk, t),
                      if (t.scheduled_start != null)
                        Text(when(t.scheduled_start!)),
                      if (t.assignee_id == widget.me.id &&
                          ['ASSIGNED', 'REWORK'].contains(t.state))
                        StartTask(sdk, t),
                    ],
                  ),
                ),
              ],
            ),
          ),
        ),
      ),
    );
    if (mounted) reload();
  }
}

class StartTask extends StatefulWidget {
  final ManagerClient sdk;
  final P076Result task;
  const StartTask(this.sdk, this.task, {super.key});
  @override
  State<StartTask> createState() => _StartState();
}

class _StartState extends State<StartTask> {
  final key = intent();
  bool busy = false;
  @override
  Widget build(BuildContext context) => FilledButton(
    onPressed: busy
        ? null
        : () async {
            setState(() => busy = true);
            try {
              await widget.sdk.p086(
                key: key,
                path: P086Path({'task_id': widget.task.id}),
                body: P086Body({'version': widget.task.version}),
              );
              if (context.mounted) Navigator.pop(context);
            } catch (e) {
              if (context.mounted) {
                setState(() => busy = false);
                ScaffoldMessenger.of(
                  context,
                ).showSnackBar(SnackBar(content: Text(describe(e))));
              }
            }
          },
    child: const Text('Start task'),
  );
}

class Load<T> extends StatefulWidget {
  const Load(this.fetch, this.render, {super.key});
  final Future<T> Function() fetch;
  final Widget Function(T) render;
  @override
  State<Load<T>> createState() => _LoadState<T>();
}

class _LoadState<T> extends State<Load<T>> {
  late Future<T> result = widget.fetch();
  @override
  Widget build(BuildContext context) => FutureBuilder<T>(
    future: result,
    builder: (c, s) {
      if (s.connectionState != ConnectionState.done) {
        return const LinearProgressIndicator();
      }
      if (s.hasError) {
        return Retry(
          describe(s.error!),
          () => setState(() => result = widget.fetch()),
        );
      }
      try {
        return widget.render(s.data as T);
      } catch (_) {
        return Retry(
          'These records could not be displayed.',
          () => setState(() => result = widget.fetch()),
        );
      }
    },
  );
}

class NativeDecision extends StatefulWidget {
  const NativeDecision(this.label, this.apply, this.done, {super.key});
  final String label;
  final Future<void> Function(String) apply;
  final VoidCallback done;
  @override
  State<NativeDecision> createState() => _DecisionState();
}

class _DecisionState extends State<NativeDecision> {
  final key = intent();
  bool busy = false;
  String? error;
  @override
  Widget build(BuildContext context) => Column(
    children: [
      if (error != null) Text(error!),
      FilledButton(
        onPressed: busy
            ? null
            : () async {
                final yes = await showDialog<bool>(
                  context: context,
                  builder: (ctx) => AlertDialog(
                    title: Text('${widget.label}?'),
                    content: const Text('Check the details before proceeding.'),
                    actions: [
                      TextButton(
                        onPressed: () => Navigator.pop(ctx, false),
                        child: const Text('Go back'),
                      ),
                      FilledButton(
                        onPressed: () => Navigator.pop(ctx, true),
                        child: const Text('Confirm'),
                      ),
                    ],
                  ),
                );
                if (yes != true || !mounted) return;
                setState(() {
                  busy = true;
                  error = null;
                });
                try {
                  await widget.apply(key);
                  if (mounted) widget.done();
                } catch (e) {
                  if (mounted) setState(() => error = describe(e));
                } finally {
                  if (mounted) setState(() => busy = false);
                }
              },
        child: Text(busy ? 'Checking…' : widget.label),
      ),
    ],
  );
}

Widget records(Iterable<Widget> items) => items.isEmpty
    ? const Padding(
        padding: EdgeInsets.symmetric(vertical: 20),
        child: Text('No records to show.'),
      )
    : Column(children: items.map((w) => Card(child: w)).toList());
