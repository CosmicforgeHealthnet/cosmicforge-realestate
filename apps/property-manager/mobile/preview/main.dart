import 'dart:convert';
import 'package:flutter/material.dart';
import 'package:intl/intl.dart';
import 'package:property_manager/main.dart' show theme, forest, ivory, gold;
import 'book.dart';

typedef Sample = Map<String, dynamic>;
List<Sample> objects(dynamic a) => (a as List).cast<Sample>();
const roles = [
  'Independent',
  'Company lead',
  'Branch manager',
  'Field officer',
  'Getting started',
];
const people = [
  'Ada Okafor',
  'Ada Okafor',
  'Kemi Bello',
  'Tomi Adeyemi',
  'Nora Musa',
];
const icons = {
  'home': Icons.home_outlined,
  'portfolio': Icons.apartment,
  'work': Icons.assignment_outlined,
  'inbox': Icons.inbox_outlined,
  'appointments': Icons.event_outlined,
  'market': Icons.storefront_outlined,
  'repair': Icons.home_repair_service_outlined,
  'experts': Icons.account_balance_outlined,
  'stays': Icons.hotel_outlined,
  'trust': Icons.key_outlined,
  'finance': Icons.account_balance_wallet_outlined,
  'reports': Icons.folder_copy_outlined,
  'team': Icons.people_alt_outlined,
  'practice': Icons.business_center_outlined,
  'settings': Icons.settings_outlined,
};
const actions = {
  'work': 'Create task',
  'inbox': 'New conversation',
  'appointments': 'Prepare quote',
  'market': 'Create listing',
  'repair': 'Request maintenance',
  'experts': 'Request professional',
  'stays': 'New reservation',
  'trust': 'Log incident',
  'finance': 'Request extra fee',
  'reports': 'Create report',
  'team': 'Invite employee',
  'practice': 'Create package',
};
const lessons = [
  ('settings', 'Review sign-in details'),
  ('practice', 'Verify your identity'),
  ('practice', 'Set up your professional profile'),
  ('practice', 'Register a company'),
  ('practice', 'Verify your business'),
  ('team', 'Invite your team'),
  ('practice', 'Set up services'),
  ('practice', 'Preview pricing'),
  ('practice', 'Publish your profile'),
  ('appointments', 'Review an appointment'),
  ('appointments', 'Check the agreement'),
  ('appointments', 'Confirm scope'),
  ('portfolio', 'Explore your portfolio'),
  ('work', 'Complete an inspection'),
  ('repair', 'Arrange a repair'),
  ('reports', 'Prepare a report'),
  ('finance', 'Review earnings'),
  ('finance', 'Check payout eligibility'),
  ('trust', 'Complete handover'),
];
void main() => runApp(const Preview());

class Preview extends StatefulWidget {
  const Preview({super.key});
  @override
  State<Preview> createState() => _PreviewState();
}

class _PreviewState extends State<Preview> {
  ThemeMode mode = ThemeMode.system;
  @override
  Widget build(BuildContext context) => MaterialApp(
    title: 'Ownesto preview',
    debugShowCheckedModeBanner: false,
    theme: theme(false),
    darkTheme: theme(true),
    themeMode: mode,
    home: Studio(
      (dark) => setState(() => mode = dark ? ThemeMode.dark : ThemeMode.light),
    ),
  );
}

class Studio extends StatefulWidget {
  const Studio(this.change, {super.key});
  final ValueChanged<bool> change;
  @override
  State<Studio> createState() => _StudioState();
}

class _StudioState extends State<Studio> {
  Sample data = jsonDecode(sampleBook);
  int role = 0, place = -1, day = 0, lesson = -1;
  bool signed = true, compact = false, offline = false;
  String page = 'home', filter = 'All', query = '', calendar = 'Day';
  final done = <int>{};
  final scroll = ScrollController();
  final search = TextEditingController();
  final hidden = <String>{};
  List<Sample> get records => objects(data['records']);
  List<Sample> get properties => objects(data['places']);
  bool get requested => items.any(
    (r) =>
        r['module'] == 'finance' &&
        (r['history'] as List? ?? []).contains('Request payout'),
  );
  String get released => requested ? '₦0' : '₦540,000';
  String get pendingCash => requested ? '₦860,000' : '₦320,000';
  bool get field => role == 3;
  bool get first => role == 4;
  bool get company => role == 1 || role == 2;
  bool get dark => Theme.of(context).brightness == Brightness.dark;
  ColorScheme get colors => Theme.of(context).colorScheme;
  String get user => people[role];
  bool allowed(String key) => field
      ? [
          'home',
          'portfolio',
          'work',
          'inbox',
          'repair',
          'trust',
          'reports',
          'settings',
        ].contains(key)
      : first
      ? ['home', 'practice', 'settings', 'team', 'inbox'].contains(key)
      : role == 2
      ? !['finance', 'practice'].contains(key)
      : company || key != 'team';
  List<Sample> get modules =>
      objects(data['modules']).where((m) => allowed(m['id'])).toList();
  List<Sample> get items => records
      .where(
        (r) =>
            allowed(r['module']) &&
            (!field || r['module'] == 'settings' || r['person'] == 'Tomi') &&
            (!first ||
                ['practice', 'settings'].contains(r['module']) ||
                r['created'] == true),
      )
      .toList();
  List<Sample> get tasks => items.where((r) => r['module'] == 'work').toList();
  List<Sample> get places => properties
      .where(
        (p) => !first && (!field || tasks.any((t) => t['place'] == p['index'])),
      )
      .toList();
  List<(String, String)> get steps => lessons.indexed
      .where(
        (e) =>
            allowed(e.$2.$1) && (![3, 4, 5].contains(e.$1) || company || first),
      )
      .map((e) => e.$2)
      .toList();
  List<Sample> get list => items
      .where((r) => r['module'] == page && (place < 0 || r['place'] == place))
      .toList();
  Sample get module => modules.firstWhere((m) => m['id'] == page);
  @override
  void dispose() {
    scroll.dispose();
    search.dispose();
    super.dispose();
  }

  void go(String target, {String tab = 'All', int property = -1}) {
    if (!allowed(target)) {
      return;
    }
    if (scroll.hasClients) {
      scroll.jumpTo(0);
    }
    search.clear();
    setState(() {
      page = target;
      filter = tab;
      place = property;
      query = '';
    });
  }

  void changeRole(int i) {
    setState(() {
      role = i;
      signed = true;
      data = jsonDecode(sampleBook);
      for (final r in records.where((r) => r['module'] == 'settings')) {
        r['person'] = user.split(' ').first;
        r['detail'] = (r['detail'] as String)
            .replaceAll(people.first, user)
            .replaceAll("AD8M3L72", data['accountIds'][role])
            .replaceAll("ad••", "${user.substring(0, 2).toLowerCase()}••");
      }
      offline = false;
      lesson = -1;
      done.clear();
      hidden.clear();
      day = 0;
    });
    go('home');
  }

  void toast(String message) {
    ScaffoldMessenger.of(context)
      ..hideCurrentSnackBar()
      ..showSnackBar(SnackBar(content: Text(message)));
  }

  Widget heading(String text) => Padding(
    padding: const EdgeInsets.only(top: 6, bottom: 10),
    child: Text(
      text,
      style: Theme.of(context).textTheme.titleLarge?.copyWith(
        fontWeight: FontWeight.bold,
        fontSize: 19,
      ),
    ),
  );
  Widget title(String text) => Padding(
    padding: const EdgeInsets.only(top: 4, bottom: 8),
    child: Text(
      text,
      style: const TextStyle(
        fontFamily: 'Fraunces',
        fontSize: 32,
        height: 1.16,
      ),
    ),
  );
  Widget block(List<Widget> children) => Card(
    child: Padding(
      padding: EdgeInsets.all(compact ? 10 : 16),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: children,
      ),
    ),
  );
  Widget badge(String status) {
    final warning = RegExp(
      'due|pending|conflict|stale|review|urgent|unconfirmed|needed',
      caseSensitive: false,
    ).hasMatch(status);
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 5),
      decoration: BoxDecoration(
        borderRadius: BorderRadius.circular(9),
        color: warning
            ? (dark ? const Color(0xff492e20) : const Color(0xfffbebd9))
            : colors.primaryContainer,
      ),
      child: Text(
        status,
        style: TextStyle(
          fontSize: 12,
          fontWeight: FontWeight.bold,
          color: warning
              ? (dark ? const Color(0xffffcc9b) : const Color(0xff803e19))
              : colors.onPrimaryContainer,
        ),
      ),
    );
  }

  Widget buttons(List<Widget> c) => Padding(
    padding: const EdgeInsets.only(bottom: 12),
    child: Wrap(spacing: 8, runSpacing: 6, children: c),
  );
  Widget categories(Set<String> values) => buttons([
    for (final key in values)
      ChoiceChip(
        label: Text(key),
        selected: key == filter,
        onSelected: (_) => setState(() => filter = key),
      ),
  ]);
  Widget row(Sample r, {bool short = false}) {
    final p = r['place'] as int;
    return ListTile(
      key: ValueKey(r['id']),
      dense: compact,
      contentPadding: EdgeInsets.zero,
      leading: Icon(icons[r['module']], color: colors.primary),
      title: Text(
        r['title'],
        style: const TextStyle(fontWeight: FontWeight.bold),
      ),
      subtitle: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(
            [
              if (p >= 0) properties[p]['name'],
              short ? r['category'] : r['detail'],
            ].join(' · '),
          ),
          const SizedBox(height: 5),
          badge(r['status']),
        ],
      ),
      trailing: const Icon(Icons.chevron_right),
      onTap: () => inspect(r),
    );
  }

  Future<T?> sheet<T>(
    String name,
    List<Widget> Function(StateSetter refresh, VoidCallback close) content, {
    bool guard = false,
  }) async {
    return showModalBottomSheet<T>(
      context: context,
      showDragHandle: !guard,
      useSafeArea: true,
      isScrollControlled: true,
      isDismissible: !guard,
      enableDrag: !guard,
      constraints: const BoxConstraints(maxWidth: 620),
      builder: (ctx) => StatefulBuilder(
        builder: (ctx, refresh) {
          void close() => Navigator.pop(ctx);
          Future<void> requestClose() async {
            if (!guard) {
              close();
              return;
            }
            final discard = await showDialog<bool>(
              context: ctx,
              builder: (dialog) => AlertDialog(
                title: const Text('Discard this draft?'),
                content: const Text('Your changes will be lost.'),
                actions: [
                  TextButton(
                    onPressed: () => Navigator.pop(dialog, false),
                    child: const Text('Keep editing'),
                  ),
                  FilledButton(
                    onPressed: () => Navigator.pop(dialog, true),
                    child: const Text('Discard'),
                  ),
                ],
              ),
            );
            if (discard == true && ctx.mounted) close();
          }

          return PopScope<T>(
            canPop: !guard,
            onPopInvokedWithResult: (didPop, _) {
              if (!didPop) requestClose();
            },
            child: Padding(
              padding: EdgeInsets.only(
                bottom: MediaQuery.viewInsetsOf(ctx).bottom,
              ),
              child: SafeArea(
                child: ListView(
                  shrinkWrap: true,
                  padding: EdgeInsets.fromLTRB(20, guard ? 16 : 0, 20, 20),
                  children: [
                    Row(
                      children: [
                        Expanded(child: heading(name)),
                        IconButton(
                          tooltip: 'Close',
                          onPressed: requestClose,
                          icon: const Icon(Icons.close),
                        ),
                      ],
                    ),
                    ...content(refresh, close),
                  ],
                ),
              ),
            ),
          );
        },
      ),
    );
  }

  void more() {
    sheet<void>(
      'All sections',
      (refresh, close) => [
        for (final m in modules)
          ListTile(
            leading: Icon(icons[m['id']]),
            title: Text(m['name']),
            subtitle: Text(m['sub']),
            onTap: () {
              close();
              go(m['id']);
            },
          ),
        ListTile(
          leading: const Icon(Icons.school_outlined),
          title: const Text('Interactive guide'),
          onTap: () {
            close();
            guide();
          },
        ),
      ],
    );
  }

  void account() {
    sheet<void>(
      'Switch workspace',
      (refresh, close) => [
        const Text('Sample data only. Switching workspace resets changes.'),
        for (int i = 0; i < roles.length; i++)
          ListTile(
            leading: CircleAvatar(child: Text(people[i][0])),
            title: Text(roles[i]),
            subtitle: Text(people[i]),
            trailing: i == role ? const Icon(Icons.check) : null,
            onTap: () {
              close();
              changeRole(i);
            },
          ),
        SwitchListTile(
          title: const Text('Dark mode'),
          value: dark,
          onChanged: (v) {
            close();
            widget.change(v);
          },
        ),

        ListTile(
          leading: const Icon(Icons.replay),
          title: const Text('Reset preview'),
          onTap: () {
            close();
            changeRole(role);
          },
        ),
        ListTile(
          leading: const Icon(Icons.logout),
          title: const Text('Sign out'),
          onTap: () {
            close();
            setState(() => signed = false);
          },
        ),
      ],
    );
  }

  void guide() {
    sheet<void>(
      'Interactive guide',
      (refresh, close) => [
        LinearProgressIndicator(value: done.length / steps.length),
        Text(
          '${done.length} of ${steps.length} reviewed. Lessons do not grant access.',
        ),
        for (final (i, step) in steps.indexed)
          ListTile(
            leading: Icon(
              done.contains(i) ? Icons.check_circle : Icons.circle_outlined,
            ),
            title: Text(step.$2),
            onTap: () {
              close();
              lesson = i;
              go(step.$1);
            },
          ),
        TextButton(
          onPressed: () {
            close();
            done.clear();
            lesson = 0;
            go(steps.first.$1);
          },
          child: const Text('Replay guide'),
        ),
      ],
    );
  }

  void settings() {
    sheet<void>(
      'Customise dashboard',
      (refresh, close) => [
        SwitchListTile(
          title: const Text('Compact display'),
          value: compact,
          onChanged: (v) {
            setState(() => compact = v);
            refresh(() {});
          },
        ),
        for (final key in [
          'Schedule',
          'Next actions',
          'Portfolio health',
          'Task activity',
          if (allowed('finance')) 'Earnings',
        ])
          CheckboxListTile(
            value: !hidden.contains(key),
            title: Text(key),
            onChanged: (v) {
              setState(() {
                if (v == true) {
                  hidden.remove(key);
                } else {
                  hidden.add(key);
                }
              });
              refresh(() {});
            },
          ),
        TextButton(
          onPressed: () {
            setState(() {
              compact = false;
              hidden.clear();
            });
            close();
          },
          child: const Text('Restore defaults'),
        ),
        FilledButton(onPressed: close, child: const Text('Done')),
      ],
    );
  }

  Widget tiles(List<(IconData, String, String, VoidCallback)> values) =>
      LayoutBuilder(
        builder: (ctx, c) {
          final columns = c.maxWidth > 680
              ? 4
              : c.maxWidth < 250 || MediaQuery.textScalerOf(ctx).scale(14) > 23
              ? 1
              : 2;
          return Wrap(
            spacing: 10,
            runSpacing: 10,
            children: [
              for (final (i, v) in values.indexed)
                SizedBox(
                  width: (c.maxWidth - 10 * (columns - 1)) / columns,
                  child: Material(
                    color: i == 0 ? forest : colors.surface,
                    shape: RoundedRectangleBorder(
                      side: BorderSide(
                        color: i == 0 ? forest : colors.outlineVariant,
                      ),
                      borderRadius: BorderRadius.circular(18),
                    ),
                    child: InkWell(
                      borderRadius: BorderRadius.circular(18),
                      onTap: v.$4,
                      child: Padding(
                        padding: const EdgeInsets.all(14),
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: [
                            Row(
                              mainAxisAlignment: MainAxisAlignment.spaceBetween,
                              children: [
                                Icon(
                                  v.$1,
                                  color: i == 0 ? gold : colors.primary,
                                ),
                                Icon(
                                  Icons.north_east,
                                  size: 17,
                                  color: i == 0 ? gold : colors.primary,
                                ),
                              ],
                            ),
                            const SizedBox(height: 8),
                            Text(
                              v.$2,
                              style: TextStyle(
                                fontWeight: FontWeight.bold,
                                fontSize: v.$2.length > 5 ? 18 : 26,
                                color: i == 0 ? ivory : null,
                              ),
                            ),
                            Text(
                              v.$3,
                              style: TextStyle(color: i == 0 ? ivory : null),
                            ),
                          ],
                        ),
                      ),
                    ),
                  ),
                ),
            ],
          );
        },
      );
  Widget agenda() {
    final today = DateTime.now().toUtc().add(const Duration(hours: 1));
    int date(Sample t) =>
        int.tryParse(
          RegExp(r'^\+(\d+)').firstMatch(t['detail'])?.group(1) ?? '',
        ) ??
        0;
    final visits =
        tasks.where((r) => calendar == 'Agenda' || date(r) == day).toList()
          ..sort((a, b) => a['detail'].toString().compareTo(b['detail']));
    return block([
      heading('Schedule'),
      buttons([
        for (final mode in ['Day', 'Week', 'Agenda'])
          ChoiceChip(
            label: Text(mode),
            selected: mode == calendar,
            onSelected: (_) => setState(() => calendar = mode),
          ),
      ]),
      if (calendar != 'Agenda')
        buttons([
          for (int i = 0; i < 7; i++)
            ChoiceChip(
              label: Text(
                DateFormat('EEE d').format(today.add(Duration(days: i))),
              ),
              selected: i == day,
              onSelected: (_) => setState(() => day = i),
            ),
        ]),
      Text(
        calendar == 'Agenda'
            ? 'Next seven days · Lagos'
            : DateFormat(
                "EEEE, d MMMM · 'Lagos'",
              ).format(today.add(Duration(days: day))),
      ),
      for (final r in visits) row(r),
      if (visits.isEmpty) const Text('No visits scheduled for this day.'),
      TextButton(
        onPressed: () => go('work'),
        child: const Text('Open work queue'),
      ),
    ]);
  }

  List<Widget> home() {
    if (first) {
      return [
        block([
          heading('Set up your practice'),
          const Text(
            'Choose your services, review verification and publish your profile.',
          ),
          FilledButton(onPressed: guide, child: const Text('Show me where')),
          for (final r in items.where((r) => r['module'] == 'practice')) row(r),
        ]),
      ];
    }
    final pending = items.where(
      (r) => r['module'] == 'inbox' && r['status'] == 'Pending',
    );
    final overdue = tasks.where((r) => r['status'] == 'Overdue');
    final sync = items.where(
      (r) => r['module'] == 'inbox' && r['status'] == 'Conflict',
    );
    final warnings = items.where((r) => r['status'] == 'Unconfirmed');
    final stale = places.where((p) => p['status'] == 'Stale');
    return [
      if (warnings.isNotEmpty || sync.isNotEmpty || stale.isNotEmpty)
        Card(
          color: dark ? const Color(0xff492e20) : const Color(0xfffbebd9),
          child: Column(
            children: [
              for (final r in [...warnings, ...sync])
                ListTile(
                  leading: const Icon(Icons.warning_amber),
                  title: Text(
                    r['status'] == 'Conflict'
                        ? 'Resolve a sync conflict'
                        : 'Check a work order receipt',
                  ),
                  trailing: const Icon(Icons.arrow_forward),
                  onTap: () => inspect(r),
                ),
              for (final p in stale)
                ListTile(
                  leading: const Icon(Icons.sync),
                  title: Text("${p['name']} needs an authority check"),
                  trailing: const Icon(Icons.arrow_forward),
                  onTap: () => go('portfolio', property: p['index']),
                ),
            ],
          ),
        ),
      tiles([
        (
          Icons.apartment,
          '${places.length}',
          'Mandates',
          () => go('portfolio'),
        ),
        (
          Icons.schedule,
          '${overdue.length}',
          'Overdue tasks',
          () => go('work', tab: 'Overdue'),
        ),
        (
          Icons.fact_check_outlined,
          '${pending.length}',
          'Approvals',
          () => go('inbox', tab: 'Pending'),
        ),
        (
          Icons.sync_problem,
          '${sync.length}',
          'Sync issues',
          () => go('inbox', tab: 'Conflict'),
        ),
      ]),
      const SizedBox(height: 12),
      buttons([
        for (final key in [
          'work',
          'repair',
          'reports',
          'team',
          'experts',
        ].where((k) => allowed(k) && (!field || k == 'work')))
          OutlinedButton.icon(
            icon: const Icon(Icons.add),
            label: Text(actions[key]!),
            onPressed: offline ? null : () => create(key),
          ),
      ]),
      if (!hidden.contains('Schedule')) agenda(),
      if (!hidden.contains('Next actions'))
        block([
          heading(field ? 'My priorities' : 'Next actions'),
          for (final r in [
            ...pending,
            ...overdue,
            ...tasks.where((t) => t['status'] == 'Scheduled'),
          ].take(4))
            row(r, short: true),
          TextButton(
            onPressed: () => go('inbox'),
            child: const Text('Review inbox'),
          ),
        ]),
      if (!hidden.contains('Portfolio health'))
        block([
          heading('Portfolio health'),
          for (final key in ['Fresh', 'Stale', 'Handover'])
            ListTile(
              title: Text(key),
              trailing: Text(
                '${places.where((p) => p['status'] == key).length}',
              ),
              subtitle: LinearProgressIndicator(
                value:
                    places.where((p) => p['status'] == key).length /
                    places.length,
              ),
              onTap: () => go('portfolio', tab: key),
            ),
        ]),
      if (!hidden.contains('Task activity')) activity(),
      if (allowed('finance') && !hidden.contains('Earnings'))
        block([
          heading('Earnings'),
          const Text('Available · NGN'),
          title(released),
          Text('Pending payout · $pendingCash'),
          TextButton(
            onPressed: () => go('finance', tab: 'Fees'),
            child: const Text('Review fees'),
          ),
        ]),
    ];
  }

  Widget activity() => block([
    heading('Task activity'),
    const Text('Completed visits · Last 7 days'),
    const SizedBox(height: 14),
    for (final (i, n) in [2, 5, 4, 3, 7, 2, 1].indexed)
      ListTile(
        dense: true,
        title: Text(
          DateFormat('EEE d MMM').format(
            DateTime.now()
                .toUtc()
                .add(const Duration(hours: 1))
                .subtract(Duration(days: 6 - i)),
          ),
        ),
        subtitle: LinearProgressIndicator(value: n / 7),
        trailing: Text('$n visits'),
        onTap: () => go('reports'),
      ),
  ]);
  Widget find() => Padding(
    padding: const EdgeInsets.only(bottom: 10),
    child: TextField(
      controller: search,
      decoration: InputDecoration(
        labelText: 'Search ${module['name']}',
        prefixIcon: const Icon(Icons.search),
        suffixIcon: query.isEmpty
            ? null
            : IconButton(
                tooltip: 'Clear search',
                icon: const Icon(Icons.close),
                onPressed: () {
                  search.clear();
                  setState(() => query = '');
                },
              ),
      ),
      onChanged: (v) => setState(() => query = v.trim().toLowerCase()),
    ),
  );
  bool matches(Sample r, List<String> fields) =>
      fields.any((key) => r[key].toString().toLowerCase().contains(query));
  List<Widget> portfolio() {
    if (place >= 0) {
      final p = properties[place];
      return [
        TextButton.icon(
          onPressed: () => go('portfolio'),
          icon: const Icon(Icons.arrow_back),
          label: const Text('All properties'),
        ),
        block([
          Facade(place),
          title(p['name']),
          Text(p['address']),
          Text("${p['type']} · ${p['units']}"),
          heading('Management authority'),
          Text("${p['owner']} · ${p['source']}"),
          Text(p['scope']),
          Align(alignment: Alignment.centerLeft, child: badge(p['status'])),
          TextButton.icon(
            icon: const Icon(Icons.refresh),
            label: const Text('Refresh authority'),
            onPressed: offline
                ? null
                : () {
                    setState(() {
                      if (p['status'] == 'Stale') {
                        p['status'] = 'Fresh';
                      }
                    });
                    toast('Sample source checked');
                  },
          ),
          if (p['status'] != 'Stale') ...[
            ExpansionTile(
              title: const Text('Documents'),
              children: [
                for (final name in [
                  'Appointment agreement',
                  'Inspection schedule',
                  'Access register',
                ])
                  ListTile(
                    leading: const Icon(Icons.description_outlined),
                    title: Text(name),
                    onTap: () => sheet<void>(
                      name,
                      (refresh, close) => [
                        heading(p['name']),
                        Text(p['scope']),
                        const Text(
                          'Monthly inspections and written summaries. Spending requires separate approval.',
                        ),
                      ],
                    ),
                  ),
              ],
            ),
            heading('Property records'),
            for (final r in items.where((r) => r['place'] == place)) row(r),
          ],
        ]),
      ];
    }
    final filtered = places
        .where(
          (p) =>
              (filter == 'All' ||
                  [p['source'], p['status']].contains(filter)) &&
              matches(p, ['name', 'address', 'owner', 'type']),
        )
        .toList();

    return [
      find(),
      categories({'All', 'Owner', 'Business', 'Fresh', 'Stale', 'Handover'}),
      if (filtered.isEmpty)
        TextButton(
          onPressed: () => go('portfolio'),
          child: const Text('No matches · Clear filters'),
        ),
      LayoutBuilder(
        builder: (ctx, c) {
          final cols = c.maxWidth > 940
              ? 3
              : c.maxWidth > 590
              ? 2
              : 1;
          return Wrap(
            spacing: 14,
            children: [
              for (final p in filtered)
                SizedBox(
                  width: (c.maxWidth - (cols - 1) * 14) / cols,
                  child: Card(
                    clipBehavior: Clip.antiAlias,
                    child: InkWell(
                      onTap: () => go('portfolio', property: p['index']),
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.stretch,
                        children: [
                          Facade(p['index']),
                          Padding(
                            padding: const EdgeInsets.all(14),
                            child: Column(
                              crossAxisAlignment: CrossAxisAlignment.start,
                              children: [
                                Wrap(
                                  spacing: 12,
                                  children: [
                                    heading(p['name']),
                                    badge(p['status']),
                                  ],
                                ),
                                Text(p['address']),
                                const Divider(),
                                Text("${p['units']} · ${p['source']} mandate"),
                              ],
                            ),
                          ),
                        ],
                      ),
                    ),
                  ),
                ),
            ],
          );
        },
      ),
    ];
  }

  List<Widget> collection() {
    final filtered = list
        .where(
          (r) =>
              (filter == 'All' ||
                  [r['status'], r['category']].contains(filter) ||
                  filter == 'Saved' && r['saved'] == true) &&
              matches(r, [
                'title',
                'person',
                'category',
                'detail',
                'status',
                'id',
              ]),
        )
        .toList();
    return [
      if (page == 'work')
        buttons([
          OutlinedButton.icon(
            icon: Icon(
              offline ? Icons.cloud_outlined : Icons.cloud_off_outlined,
            ),
            onPressed: () => setState(() => offline = !offline),
            label: Text(offline ? 'Reconnect' : 'Work offline'),
          ),
          OutlinedButton.icon(
            icon: const Icon(Icons.bookmark_border),
            label: const Text('Saved visits'),
            onPressed: () => setState(() => filter = 'Saved'),
          ),
        ]),
      if (page == 'finance')
        tiles([
          (
            Icons.wallet_outlined,
            released,
            'Available',
            () => go(page, tab: 'Earnings'),
          ),
          (
            Icons.schedule,
            pendingCash,
            'Pending',
            () => go(page, tab: 'Payouts'),
          ),
          (
            Icons.description_outlined,
            '₦75,000',
            'Due · NGN',
            () => go(page, tab: 'Fees'),
          ),
          (
            Icons.payments_outlined,
            'US\$240',
            'Due · USD',
            () => go(page, tab: 'Fees'),
          ),
        ]),
      if (page == 'reports') activity(),
      if (page == 'team' && !first)
        block([
          heading('Team workload'),
          for (final name in ['Ada', 'Kemi', 'Tomi'])
            ListTile(
              title: Text(name),
              subtitle: Text(
                "${tasks.where((r) => r['person'] == name).length} visits",
              ),
              onTap: () {
                go('work');
                setState(() {
                  search.text = name;
                  query = name.toLowerCase();
                });
              },
            ),
        ]),
      if (['practice', 'settings'].contains(page))
        block([
          heading(user),
          Text(
            page == 'settings'
                ? "Ownesto ID · ${data['accountIds'][role]}"
                : 'Residential management · Lagos',
          ),
          TextButton(
            onPressed: account,
            child: const Text('Account and appearance'),
          ),
        ]),
      if (actions.containsKey(page) && (!field || page == 'work'))
        Padding(
          padding: const EdgeInsets.only(bottom: 10, top: 8),
          child: FilledButton.icon(
            onPressed: offline ? null : () => create(page),
            icon: const Icon(Icons.add),
            label: Text(actions[page]!),
          ),
        ),
      find(),
      categories({
        'All',
        for (final r in list) r['category'] as String,
        filter,
      }),
      block([
        heading(filter == 'All' ? module['name'] : filter),
        if (filtered.isEmpty)
          TextButton(
            onPressed: () => go(page),
            child: const Text('No matches · Show all'),
          ),
        for (final r in filtered) row(r),
      ]),
    ];
  }

  void inspect(Sample r) {
    final p = r['place'] < 0 ? null : properties[r['place']];
    final flow = objects(r['flow']);
    final work = r['module'] == 'work';
    final denied =
        field &&
        flow.isNotEmpty &&
        RegExp(
          'approve|revoke|transfer|sign|grant',
          caseSensitive: false,
        ).hasMatch(flow.first['label']);
    final locked =
        p?['status'] == 'Stale' ||
        (p?['status'] == 'Handover' &&
            !['trust', 'inbox', 'work'].contains(r['module']));
    sheet<void>(
      r['category'],
      (refresh, close) => [
        badge(r['status']),
        title(r['title']),
        Text("${r['id']} · ${r['detail']}"),
        if (p != null)
          ListTile(
            leading: const Icon(Icons.place_outlined),
            title: Text(p['name']),
            subtitle: Text(p['address']),
            onTap: () {
              close();
              go('portfolio', property: p['index']);
            },
          ),
        Text("Assigned to ${r['person']}"),
        if (p != null) Text("Authority · ${p['source']} · ${p['status']}"),
        if (r['notes'] != null) Text(r['notes']),
        ...answers(r['responses'] ?? {}),
        if (r['category'] == 'Sync')
          const Text(
            'Source has two photos. This device has three photos and an updated note.',
          ),
        if (r['category'] == 'Quotes')
          const Text(
            'Coastline · ₦185,000 · 12 months cover\nDawn · ₦214,000 · 18 months cover',
          ),
        if (r['category'] == 'Pricing')
          const Text('12 homes at ₦50,000 = ₦600,000 before extras'),
        if (r['module'] == 'reports') heading('Sample report · $user'),
        if (r['category'] == 'Messages')
          const Text('Can we confirm a convenient time for the visit?'),
        heading(work ? 'Visit checklist' : 'Review points'),
        for (final text in r['checks'])
          ListTile(
            leading: const Icon(Icons.check_circle_outline),
            title: Text(text),
          ),
        if (r['history'] != null) ...[
          heading('Timeline'),
          for (final event in r['history'])
            ListTile(leading: const Icon(Icons.history), title: Text(event)),
        ],
        if (work)
          TextButton.icon(
            icon: const Icon(Icons.bookmark_add_outlined),
            label: Text(
              r['saved'] == true ? 'Remove saved visit' : 'Save for offline',
            ),
            onPressed: () {
              setState(() => r['saved'] = r['saved'] != true);
              refresh(() {});
            },
          ),
        if (locked || denied)
          const Text(
            'Check property authority or ask a supervisor before acting.',
          )
        else if (offline &&
            (!work ||
                r['saved'] != true ||
                flow.firstOrNull?['label'] == 'Sync visit'))
          const Text('Reconnect or open a saved visit.')
        else if (flow.isNotEmpty)
          FilledButton(
            onPressed: () {
              close();
              change(r, flow.first);
            },
            child: Text(flow.first['label']),
          ),
        if (!field &&
            !offline &&
            !locked &&
            [
              'Offered',
              'Pending',
              'Invited',
              'In review',
            ].contains(r['status']))
          TextButton(
            onPressed: () {
              close();
              change(r, {
                'label': work ? 'Request rework' : 'Decline',
                'to': work ? 'Rework requested' : 'Declined',
              });
            },
            child: Text(work ? 'Request rework' : 'Decline'),
          ),
      ],
    );
  }

  Sample defaults(String label) {
    final Sample fields = data['choices'][label] ?? {};
    return fields.map((key, options) => MapEntry(key, options.first));
  }

  List<Widget> answers(Sample selected) => [
    for (final e in selected.entries)
      ListTile(
        dense: true,
        contentPadding: EdgeInsets.zero,
        title: Text(e.key),
        subtitle: Text(e.value),
      ),
  ];
  List<Widget> controls(String label, Sample selected, StateSetter refresh) => [
    for (final key in selected.keys)
      Padding(
        padding: const EdgeInsets.only(top: 12),
        child: DropdownButtonFormField<String>(
          key: ValueKey(key),
          initialValue: selected[key],
          isExpanded: true,
          decoration: InputDecoration(labelText: key),
          items: [
            for (final option in data['choices'][label][key])
              DropdownMenuItem<String>(
                value: option,
                child: Text(option, overflow: TextOverflow.ellipsis),
              ),
          ],
          onChanged: (v) => refresh(() => selected[key] = v!),
        ),
      ),
  ];
  void change(Sample r, Sample action) {
    String notes = '';
    final checked = <String>{};
    final work = r['module'] == 'work';
    final needsReason = ['Decline', 'Request rework'].contains(action['label']);
    bool review = false;
    String? error;
    final selected = defaults(action['label']);
    sheet<void>(
      action['label'],
      (refresh, close) => [
        heading(r['title']),
        Text(r['detail']),
        if (!review) ...[
          ...controls(action['label'], selected, refresh),
          for (final check in [
            ...r['checks'],
            if (work || ['Insurance', 'Verification'].contains(r['category']))
              'Include sample evidence',
          ])
            CheckboxListTile(
              contentPadding: EdgeInsets.zero,
              value: checked.contains(check),
              title: Text(check),
              onChanged: (v) => refresh(() {
                if (v == true) {
                  checked.add(check);
                } else {
                  checked.remove(check);
                }
              }),
            ),
          TextFormField(
            initialValue: notes,
            maxLines: 3,
            decoration: InputDecoration(
              labelText: needsReason ? 'Reason' : 'Notes',
              hintText: 'Sample information only',
            ),
            onChanged: (v) => notes = v.trim(),
          ),
          if (error != null)
            Text(error!, style: TextStyle(color: colors.error)),
          const SizedBox(height: 12),
          FilledButton(
            onPressed: () => refresh(() {
              if ((needsReason || action['label'] == 'Send a message') &&
                  notes.isEmpty) {
                error = 'Add a reason before continuing.';
                return;
              }
              if (work &&
                  action['label'].startsWith('Submit') &&
                  !checked.containsAll((r['checks'] as List).cast<String>())) {
                error = 'Complete the visit checks first.';
                return;
              }
              review = true;
            }),
            child: const Text('Review details'),
          ),
        ] else ...[
          const Text('No submission leaves the preview.'),
          ...answers(selected),
          for (final c in checked) Text('✓ $c'),
          Text(notes),
          TextButton(
            onPressed: () => refresh(() => review = false),
            child: const Text('Back to edit'),
          ),
          FilledButton(
            onPressed: () {
              close();
              setState(() {
                final flow = objects(r['flow']);
                final status = offline ? 'Saved offline' : action['to'];
                r['status'] = status;
                if (action['label'] == 'Request payout') {
                  r['title'] = "Transfer request · ${r['id']}";
                  r['category'] = 'Payouts';
                }
                if (notes.isNotEmpty) r['notes'] = notes;
                r['responses'] = {
                  ...?r['responses'] as Sample?,
                  ...selected,
                  for (final c in checked) c: 'Checked',
                };
                r['history'] = [action['label'], ...?r['history'] as List?];
                r['flow'] = <Sample>[
                  if (offline) {'label': 'Sync visit', 'to': action['to']},
                  if (!needsReason) ...flow.skip(1),
                  if (needsReason && work) ...[
                    {'label': 'Submit visit', 'to': 'In review'},
                    ...flow,
                  ],
                ];
              });
              inspect(r);
            },
            child: Text(action['label']),
          ),
        ],
      ],
      guard: true,
    );
  }

  void create(String key) {
    final selected = defaults(actions[key]!);
    final route = (data['drafts'][key] as List).cast<String>();
    final candidates = ['practice', 'team'].contains(key)
        ? <Sample>[]
        : places.where((p) => p['status'] == 'Fresh').toList();
    final samples = records.where((r) => r['module'] == key).toList();
    final options = samples.map((r) => r['category'] as String).toSet();
    String name = '',
        notes = '',
        category = route.first,
        owner = user.split(' ').first;
    int id = candidates.firstOrNull?['index'] ?? -1;
    TimeOfDay time = const TimeOfDay(hour: 9, minute: 30);
    bool review = false;
    String? error;
    sheet<void>(
      actions[key]!,
      (refresh, close) => [
        if (!review) ...[
          TextFormField(
            initialValue: name,
            decoration: const InputDecoration(
              labelText: 'Title',
              hintText: 'Use sample details',
            ),
            onChanged: (v) => name = v.trim(),
          ),
          const SizedBox(height: 12),
          if (id >= 0)
            DropdownButtonFormField<int>(
              isExpanded: true,
              initialValue: id,
              decoration: const InputDecoration(labelText: 'Property'),
              items: [
                for (final p in candidates)
                  DropdownMenuItem<int>(
                    value: p['index'],
                    child: Text(p['name']),
                  ),
              ],
              onChanged: (v) => id = v!,
            ),

          ...controls(actions[key]!, selected, refresh),
          const SizedBox(height: 12),
          if (['work', 'reports'].contains(key))
            DropdownButtonFormField<String>(
              isExpanded: true,
              initialValue: category,
              decoration: const InputDecoration(labelText: 'Category'),
              items: [
                for (final option in options)
                  DropdownMenuItem(value: option, child: Text(option)),
              ],
              onChanged: (v) => category = v!,
            ),
          if (key == 'work') ...[
            const SizedBox(height: 12),
            if (!field)
              DropdownButtonFormField<String>(
                initialValue: owner,
                isExpanded: true,
                decoration: const InputDecoration(labelText: 'Assignee'),
                items: [
                  for (final option in ['Ada', 'Kemi', 'Tomi'])
                    DropdownMenuItem(value: option, child: Text(option)),
                ],
                onChanged: (v) => owner = v!,
              ),
            ListTile(
              title: const Text('Time in Lagos'),
              subtitle: Text(time.format(context)),
              trailing: const Icon(Icons.schedule),
              onTap: () async {
                final t = await showTimePicker(
                  context: context,
                  initialTime: time,
                );
                if (t != null && mounted) {
                  refresh(() => time = t);
                }
              },
            ),
          ],
          const SizedBox(height: 12),
          TextFormField(
            initialValue: notes,
            maxLines: 3,
            decoration: const InputDecoration(labelText: 'Notes'),
            onChanged: (v) => notes = v.trim(),
          ),
          if (error != null)
            Text(error!, style: TextStyle(color: colors.error)),
          const SizedBox(height: 12),
          FilledButton(
            onPressed: () => refresh(() {
              if (name.isEmpty) {
                error = 'Add a title to continue.';
              } else {
                review = true;
              }
            }),
            child: const Text('Review details'),
          ),
        ] else ...[
          heading(name),
          Text(category),
          ...answers(selected),
          if (id >= 0) Text(properties[id]['name']),
          if (key == 'work') Text('${time.format(context)} · $owner'),
          Text(notes),
          const Text('Sample data only'),
          TextButton(
            onPressed: () => refresh(() => review = false),
            child: const Text('Back to edit'),
          ),
          FilledButton(
            onPressed: () {
              final source = samples.firstWhere(
                (s) => s['category'] == category,
              );
              final delta = selected.containsKey('Day')
                  ? (data['choices'][actions[key]]['Day'] as List).indexOf(
                      selected['Day'],
                    )
                  : 0;
              final record = <String, dynamic>{
                'created': true,
                'responses': selected,
                'id': 'PM-${2101 + records.length}',
                'title': name,
                'category': category,
                'module': key,
                'place': id,
                'person': owner,
                'status': key == 'work' ? 'Scheduled' : 'Draft',
                'notes': notes,
                'detail': key == 'work'
                    ? (delta > 0 ? '+$delta ' : '') + time.format(context)
                    : category,
                'checks': source['checks'],
                'flow': <Sample>[
                  for (int index = 1; index < route.length; index += 2)
                    {'label': route[index], 'to': route[index + 1]},
                ],
              };
              records.insert(0, record);
              close();
              go(key);
              inspect(record);
            },
            child: Text(actions[key]!),
          ),
        ],
      ],
      guard: true,
    );
  }

  @override
  Widget build(BuildContext context) {
    if (!signed) {
      return SampleEntry(changeRole);
    }
    final links = modules.take(4).toList();
    final selected = links.indexWhere((m) => m['id'] == page);
    final homeView = page == 'home';
    return PopScope(
      canPop: homeView,
      onPopInvokedWithResult: (popped, result) {
        if (!popped) {
          go(place >= 0 ? 'portfolio' : 'home');
        }
      },
      child: Scaffold(
        appBar: AppBar(
          backgroundColor: forest,
          foregroundColor: ivory,
          titleSpacing: 14,
          title: Image.asset(
            'assets/wordmark.png',
            width: 112,
            semanticLabel: 'Ownesto',
          ),
          actions: [
            IconButton(
              tooltip: 'Interactive guide',
              onPressed: guide,
              icon: const Icon(Icons.help_outline),
            ),
            IconButton(
              tooltip: 'Switch workspace',
              onPressed: account,
              icon: const Icon(Icons.account_circle_outlined),
            ),
          ],
        ),
        body: SafeArea(
          child: Align(
            alignment: Alignment.topCenter,
            child: ConstrainedBox(
              constraints: const BoxConstraints(maxWidth: 1120),
              child: ListView(
                controller: scroll,
                padding: const EdgeInsets.fromLTRB(16, 12, 16, 36),
                children: [
                  Row(
                    children: [
                      Expanded(
                        child: Align(
                          alignment: Alignment.centerLeft,
                          child: TextButton.icon(
                            onPressed: account,
                            icon: const Icon(Icons.unfold_more),
                            label: Text(roles[role]),
                          ),
                        ),
                      ),
                      badge('Preview'),
                    ],
                  ),
                  if (offline)
                    TextButton.icon(
                      onPressed: () => setState(() => offline = false),
                      icon: const Icon(Icons.wifi_off),
                      label: const Text('Offline preview · Reconnect'),
                    ),
                  if (lesson >= 0)
                    block([
                      heading(steps[lesson].$2),
                      Text(
                        'Guide · ${lesson + 1} of ${steps.length} · Review sample records only.',
                      ),
                      buttons([
                        TextButton(
                          onPressed: () => go(steps[lesson].$1),
                          child: const Text('Show me where'),
                        ),
                        TextButton(
                          onPressed: () {
                            done.add(lesson);
                            if (lesson + 1 < steps.length) {
                              lesson++;
                              go(steps[lesson].$1);
                            } else {
                              setState(() => lesson = -1);
                            }
                          },
                          child: const Text('Mark reviewed'),
                        ),
                        TextButton(
                          onPressed: () => setState(() => lesson = -1),
                          child: const Text('Pause'),
                        ),
                      ]),
                    ]),
                  title(
                    homeView
                        ? "${first ? 'Welcome' : 'Today'}, ${user.split(' ').first}"
                        : module['name'],
                  ),
                  Text(
                    homeView
                        ? DateFormat("EEEE, d MMMM · 'Lagos'").format(
                            DateTime.now().toUtc().add(
                              const Duration(hours: 1),
                            ),
                          )
                        : module['sub'],
                  ),
                  if (homeView && !first)
                    Align(
                      alignment: Alignment.centerLeft,
                      child: TextButton.icon(
                        icon: const Icon(Icons.tune),
                        onPressed: settings,
                        label: const Text('Customise dashboard'),
                      ),
                    ),
                  const SizedBox(height: 10),
                  if (homeView)
                    ...home()
                  else if (page == 'portfolio')
                    ...portfolio()
                  else
                    ...collection(),
                  const Padding(
                    padding: EdgeInsets.symmetric(vertical: 16),
                    child: Text(
                      'Sample data · Changes reset on workspace switch or restart',
                      textAlign: TextAlign.center,
                    ),
                  ),
                ],
              ),
            ),
          ),
        ),
        bottomNavigationBar: NavigationBar(
          selectedIndex: selected < 0 ? links.length : selected,
          onDestinationSelected: (i) {
            if (i == links.length) {
              more();
            } else {
              go(links[i]['id']);
            }
          },
          destinations: [
            for (final m in links)
              NavigationDestination(
                icon: Icon(icons[m['id']]),
                label: m['id'] == 'home' ? 'Home' : m['name'],
              ),
            const NavigationDestination(
              icon: Icon(Icons.more_horiz),
              label: 'More',
            ),
          ],
        ),
      ),
    );
  }
}

class SampleEntry extends StatefulWidget {
  const SampleEntry(this.enter, {super.key});
  final ValueChanged<int> enter;
  @override
  State<SampleEntry> createState() => _Entry();
}

class _Entry extends State<SampleEntry> {
  String mode = 'Sign in', digits = '';
  bool sent = false;
  String? error;
  @override
  Widget build(BuildContext context) => Scaffold(
    body: SafeArea(
      child: ListView(
        padding: const EdgeInsets.all(24),
        children: [
          const Facade(0),
          const SizedBox(height: 24),
          Text(
            sent ? 'Check your messages' : mode,
            style: const TextStyle(fontFamily: 'Fraunces', fontSize: 34),
          ),
          const Text('Preview only · ada@example.test'),
          const SizedBox(height: 16),
          if (sent) ...[
            const Text('No message was sent. Use preview code 123456.'),
            TextField(
              maxLength: 6,
              keyboardType: TextInputType.number,
              decoration: InputDecoration(
                labelText: 'Preview code',
                errorText: error,
              ),
              onChanged: (v) => digits = v,
            ),
          ],
          FilledButton(
            onPressed: () {
              if (!sent) {
                setState(() => sent = true);
              } else if (digits != '123456') {
                setState(() => error = 'Enter the displayed preview code.');
              } else {
                widget.enter(mode == 'Register' ? 4 : 0);
              }
            },
            child: Text(sent ? 'Verify code' : 'Show sample code'),
          ),
          if (sent)
            TextButton(
              onPressed: () => setState(() {
                sent = false;
                error = null;
                digits = '';
              }),
              child: const Text('Change details'),
            )
          else
            for (final name in ['Sign in', 'Register', 'Recovery'])
              if (mode != name)
                TextButton(
                  onPressed: () => setState(() => mode = name),
                  child: Text(name),
                ),
        ],
      ),
    ),
  );
}

class Facade extends StatelessWidget {
  const Facade(this.index, {super.key});
  final int index;
  @override
  Widget build(BuildContext context) => AspectRatio(
    aspectRatio: 2.25,
    child: CustomPaint(painter: _Landscape(index)),
  );
}

class _Landscape extends CustomPainter {
  _Landscape(this.id);
  final int id;
  @override
  void paint(Canvas canvas, Size size) {
    canvas.scale(size.width / 400, size.height / 180);
    const clay = Color(0xffbb6d45), leaf = Color(0xff627959);
    void box(double x, double y, double w, double h, Color c) =>
        canvas.drawRect(Rect.fromLTWH(x, y, w, h), Paint()..color = c);
    box(
      0,
      0,
      400,
      180,
      [
        const Color(0xffebd9b8),
        const Color(0xffcddfdc),
        const Color(0xffb9d1da),
        const Color(0xffe6c6a9),
      ][id % 4],
    );
    canvas.drawCircle(
      Offset(id.isEven ? 320 : 70, 48),
      32,
      Paint()..color = ivory,
    );
    box(0, 111, 400, 69, leaf);
    if (id != 5) {
      box(78, 66, 253, 99, clay);
      box(254, 66, 77, 99, ivory);
      final floors = (id == 4 || id == 7) ? 2 : 3 + id % 3;
      for (int i = 0; i < floors; i++) {
        final y = 140.0 - i * 27;
        box(109, y - 7, 155, 27, ivory);
        box(174, y - 2, 85, 22, clay);
        for (final x in [125.0, 146.0, 184.0, 207.0, 230.0]) {
          box(x, y - 2, 18, 22, forest);
        }
        if (i < 3) {
          box(85, y, 16, 20, forest);
          box(274, y, 36, 21, forest);
        }
      }
    }
    for (final x in [38.0, 68.0, 328.0, 364.0]) {
      canvas.drawOval(
        Rect.fromCenter(center: Offset(x, 104), width: 42, height: 91),
        Paint()..color = forest,
      );
      box(x - 1, 98, 3, 69, leaf);
    }
    box(0, 164, 400, 16, forest);
  }

  @override
  bool shouldRepaint(_Landscape old) => old.id != id;
}
