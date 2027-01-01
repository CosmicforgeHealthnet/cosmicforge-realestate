import 'dart:async';
import 'dart:convert';
import 'package:crypto/crypto.dart';
import 'package:flutter/material.dart';
import 'package:intl/intl.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'tools.dart';
import 'tool_sheet.dart';
import 'gateway.dart';
import 'company_performance.dart';
import 'models.dart';
import 'session_controller.dart';

String displayWords(String value) {
  final text = value.replaceAll('_', ' ').toLowerCase();
  return text.isEmpty ? 'Unknown' : text[0].toUpperCase() + text.substring(1);
}

class WorkspaceGuide {
  WorkspaceGuide(this.store, WorkspaceScope scope)
    : prefix =
          'ownesto.v2.${sha256.convert(utf8.encode('${scope.accountId}/${scope.workspaceId}'))}';
  final SharedPreferences store;
  final String prefix;
  String get step => store.getString('$prefix.guide') ?? 'welcome';
  bool get hidden => store.getBool('$prefix.hideAmounts') ?? false;
  Future<bool> save(String value) => store.setString('$prefix.guide', value);
  Future<bool> mask(bool value) => store.setBool('$prefix.hideAmounts', value);
}

class GuidePanel extends StatelessWidget {
  const GuidePanel({
    super.key,
    required this.title,
    required this.text,
    required this.controls,
  });
  final String title, text;
  final List<Widget> controls;
  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return Card(
      margin: const EdgeInsets.only(bottom: 16),
      shape: RoundedRectangleBorder(
        borderRadius: BorderRadius.circular(14),
        side: BorderSide(color: theme.colorScheme.secondary, width: 2),
      ),
      child: Padding(
        padding: const EdgeInsets.all(16),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Semantics(
              liveRegion: true,
              header: true,
              child: Text(title, style: theme.textTheme.titleLarge),
            ),
            const SizedBox(height: 8),
            Text(text),
            const SizedBox(height: 10),
            Wrap(spacing: 6, runSpacing: 4, children: controls),
          ],
        ),
      ),
    );
  }
}

class PortfolioHome extends StatefulWidget {
  const PortfolioHome({
    super.key,
    required this.session,
    required this.api,
    required this.guide,
    required this.open,
    required this.settings,
    required this.team,
    this.operations,
    this.disputes,
    this.managers,
    this.rights,
    this.transfers,
    this.sales,
    this.claims,
    this.reports,
    this.inventory,
    this.offers,
    this.authority,
    this.supply,
    this.projects,
    this.passports,
    this.inbox,
    this.professionals,
  });
  final SessionController session;
  final Gateway api;
  final WorkspaceGuide guide;
  final ValueChanged<String?> open;
  final VoidCallback settings, team;
  final VoidCallback? reports,
      professionals,
      disputes,
      managers,
      rights,
      transfers,
      sales,
      claims,
      inventory,
      offers,
      authority,
      inbox,
      supply,
      projects,
      passports;
  final void Function(OwnerTool, String?)? operations;
  @override
  State<PortfolioHome> createState() => _PortfolioHomeState();
}

class _PortfolioHomeState extends State<PortfolioHome> {
  DashboardSnapshot? data;
  bool loading = true;
  late bool hide = widget.guide.hidden;
  late String step = widget.guide.step;
  final anchor = GlobalKey();
  String? warning;
  bool get personal => widget.session.current?.kind == WorkspaceKind.individual;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) => load());
  }

  Future<void> load() async {
    if (!mounted || !personal) return;
    setState(() => loading = true);
    await widget.session.waitUntilIdle();
    if (!mounted) return;
    final result = await widget.session.canonicalRequest(widget.api.dashboard);
    if (mounted) {
      setState(() {
        loading = false;
        data = result;
      });
    }
  }

  Future<void> persist(Future<bool> action) async {
    try {
      if (await action) return;
    } catch (_) {}
    if (mounted) {
      setState(
        () => warning = 'This change applies until you leave this screen.',
      );
    }
  }

  void guide(String value) {
    setState(() => step = value);
    unawaited(persist(widget.guide.save(value)));
    if (value == 'portfolio') {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        final target = anchor.currentContext;
        if (target != null) Scrollable.ensureVisible(target, alignment: 0.42);
      });
    }
  }

  void recent(WorkspaceTool tool) {
    final key = '${widget.guide.prefix}.tools.recent';
    final last = widget.guide.store.getStringList(key) ?? [];
    unawaited(
      persist(
        widget.guide.store.setStringList(key, [
          tool.name,
          ...last.where((v) => v != tool.name).take(3),
        ]),
      ),
    );
  }

  Map<WorkspaceTool, VoidCallback> directory(Workspace w) => {
    WorkspaceTool.portfolio: () => open(),
    if (personal && widget.operations != null) ...{
      WorkspaceTool.listings: () =>
          widget.operations!(OwnerTool.listings, null),
      WorkspaceTool.inquiries: () =>
          widget.operations!(OwnerTool.inquiries, null),
      WorkspaceTool.viewings: () =>
          widget.operations!(OwnerTool.viewings, null),
      WorkspaceTool.applications: () =>
          widget.operations!(OwnerTool.applications, null),
      WorkspaceTool.agreements: () =>
          widget.operations!(OwnerTool.agreements, null),
      WorkspaceTool.tenancies: () => widget.operations!(OwnerTool.leases, null),
      WorkspaceTool.stays: () => widget.operations!(OwnerTool.stays, null),
      WorkspaceTool.maintenance: () =>
          widget.operations!(OwnerTool.maintenance, null),
    },
    if (personal && w.role == "OWNER" && widget.disputes != null)
      WorkspaceTool.disputes: widget.disputes!,
    if (personal && w.role == "OWNER" && widget.managers != null)
      WorkspaceTool.managers: widget.managers!,
    if (personal && w.role == "OWNER" && widget.rights != null)
      WorkspaceTool.rights: widget.rights!,
    if (personal && w.role == "OWNER" && widget.transfers != null)
      WorkspaceTool.transfers: widget.transfers!,
    if (personal && w.role == "OWNER" && widget.sales != null)
      WorkspaceTool.sales: widget.sales!,
    if (widget.claims != null &&
        (personal && w.role == "OWNER" ||
            !personal && w.role == "REPRESENTATIVE"))
      WorkspaceTool.claims: widget.claims!,
    if (personal && widget.reports != null)
      WorkspaceTool.reports: widget.reports!,
    if (widget.supply != null) WorkspaceTool.supply: widget.supply!,
    if (widget.projects != null) WorkspaceTool.projects: widget.projects!,
    if (widget.passports != null) WorkspaceTool.passports: widget.passports!,
    if (widget.inbox != null) WorkspaceTool.inbox: widget.inbox!,
    if (!personal && widget.inventory != null)
      WorkspaceTool.inventory: widget.inventory!,
    if (!personal && widget.offers != null)
      WorkspaceTool.offers: widget.offers!,
    if (!personal && widget.authority != null)
      WorkspaceTool.authority: widget.authority!,
    if (widget.professionals != null)
      WorkspaceTool.professionals: widget.professionals!,
    if (!personal && w.role == 'REPRESENTATIVE')
      WorkspaceTool.team: widget.team,
    WorkspaceTool.settings: widget.settings,
    WorkspaceTool.help: () => guide('welcome'),
  };

  Future<void> allTools(Workspace w) async {
    final before = widget.guide.prefix;
    final selected = await showModalBottomSheet<WorkspaceTool>(
      context: context,
      isScrollControlled: true,
      useSafeArea: true,
      showDragHandle: true,
      builder: (_) => ToolSheet(
        prefix: before,
        store: widget.guide.store,
        enabled: directory(w).keys,
      ),
    );
    if (!mounted ||
        selected == null ||
        widget.session.busy ||
        widget.guide.prefix != before) {
      return;
    }
    final current = widget.session.current;
    if (current == null || current.id != w.id) return;
    final action = directory(current)[selected];
    if (action == null) return;
    if (selected != WorkspaceTool.portfolio) recent(selected);
    action();
  }

  void open([String? status]) {
    recent(WorkspaceTool.portfolio);
    if (step == 'portfolio' || step == 'draft') {
      guide(personal ? 'draft' : 'complete');
    }
    widget.open(status);
  }

  Widget walkthrough(Workspace w) {
    if (step == 'welcome') {
      return GuidePanel(
        title: 'Welcome to Ownesto',
        text: personal
            ? 'Your personal workspace keeps your properties and income separate from company records.'
            : 'You are working in ${w.title} as ${displayWords(w.role)}. Your membership determines which records you can open.',
        controls: [
          FilledButton(
            onPressed: () => guide('switch'),
            child: const Text('Show me around'),
          ),
          OutlinedButton(
            onPressed: widget.session.busy
                ? null
                : () {
                    guide(personal ? 'draft' : 'complete');
                    widget.open(null);
                  },
            child: const Text('Start my first task'),
          ),
          TextButton(
            onPressed: () => guide('skipped'),
            child: const Text('Maybe later'),
          ),
        ],
      );
    }
    if (step == 'switch' || step == 'portfolio') {
      final first = step == 'switch';
      return GuidePanel(
        title: first ? '1 · Switch workspaces' : '2 · Open your portfolio',
        text: first
            ? 'Use the arrows above to return to your account’s personal and company workspaces.'
            : 'Open the highlighted properties control below. ${personal ? 'You can save a draft before submitting evidence.' : 'Your assigned inventory is checked against your current role.'}',
        controls: [
          if (!first)
            TextButton(
              onPressed: () => guide('switch'),
              child: const Text('Back'),
            ),
          if (first)
            FilledButton(
              onPressed: () => guide('portfolio'),
              child: const Text('Next'),
            ),
          TextButton(
            onPressed: () => guide('paused:$step'),
            child: const Text('Pause'),
          ),
          TextButton(
            onPressed: () => guide('skipped'),
            child: const Text('Skip'),
          ),
        ],
      );
    }
    return Wrap(
      children: [
        if (step.startsWith('paused:') || step == 'draft')
          TextButton.icon(
            icon: const Icon(Icons.play_arrow),
            label: const Text('Resume walkthrough'),
            onPressed: widget.session.busy
                ? null
                : () {
                    final value = step.split(':').last;
                    if (value == 'draft') {
                      guide('draft');
                      widget.open(null);
                    } else {
                      guide(value);
                    }
                  },
          ),
        TextButton.icon(
          icon: const Icon(Icons.help_outline),
          label: Text(
            step == 'complete' ? 'Replay walkthrough' : 'Restart walkthrough',
          ),
          onPressed: () => guide('switch'),
        ),
      ],
    );
  }

  Widget breakdown(
    String title,
    Map<String, int> values, {
    bool drill = false,
    bool listings = false,
  }) {
    final max = values.values.fold(0, (a, b) => a > b ? a : b);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Text(title, style: Theme.of(context).textTheme.titleMedium),
        if (values.isEmpty)
          const Padding(
            padding: EdgeInsets.symmetric(vertical: 10),
            child: Text('No records reported.'),
          ),
        for (final item in values.entries)
          ListTile(
            contentPadding: EdgeInsets.zero,
            title: Text(displayWords(item.key)),
            subtitle: ExcludeSemantics(
              child: LinearProgressIndicator(
                value: max == 0 ? 0 : item.value / max,
              ),
            ),
            trailing: Text(
              '${item.value}',
              style: Theme.of(context).textTheme.titleMedium,
            ),
            onTap: listings && OwnerTool.listings.statuses.contains(item.key)
                ? () => widget.operations?.call(OwnerTool.listings, item.key)
                : drill &&
                      {
                        'DRAFT',
                        'ACTIVE',
                        'RESTRICTED',
                        'TRANSFER_PENDING',
                        'ARCHIVED',
                      }.contains(item.key)
                ? () => open(item.key)
                : null,
          ),
      ],
    );
  }

  static const labels = {
    'PORTFOLIO': 'Portfolio',
    'RENT': 'Rent and deposits',
    'INSIGHTS': 'Listings',
    'CALENDAR': 'Calendar',
    'LEADS': 'Sales and rental pipeline',
    'MAINTENANCE': 'Operations',
    'SHORTLET': 'Short lets',
  };
  List<String> selected(DashboardSnapshot snapshot) => snapshot.widgets.isEmpty
      ? labels.keys.toList()
      : snapshot.widgets.where(labels.containsKey).toSet().toList();

  Future<void> customise(DashboardSnapshot snapshot) async {
    final layout = selected(snapshot);
    final updated = await showModalBottomSheet<List<String>>(
      context: context,
      useSafeArea: true,
      isScrollControlled: true,
      builder: (context) => SafeArea(
        child: FractionallySizedBox(
          heightFactor: 0.87,
          child: StatefulBuilder(
            builder: (context, edit) => ListView(
              padding: const EdgeInsets.all(20),
              children: [
                Text(
                  'Customise dashboard',
                  style: Theme.of(context).textTheme.headlineMedium,
                ),
                const SizedBox(height: 8),
                const Text(
                  'Items needing attention always stay visible. Your personal layout follows your account.',
                ),
                for (final key in [
                  ...layout,
                  ...labels.keys.where((key) => !layout.contains(key)),
                ])
                  CheckboxListTile(
                    value: layout.contains(key),
                    title: Text(labels[key]!),
                    secondary: layout.indexOf(key) > 0
                        ? IconButton(
                            tooltip: 'Move up ${labels[key]}',
                            onPressed: () => edit(() {
                              final index = layout.indexOf(key);
                              layout.removeAt(index);
                              layout.insert(index - 1, key);
                            }),
                            icon: const Icon(Icons.arrow_upward),
                          )
                        : null,
                    onChanged: (enabled) => edit(() {
                      if (enabled == true) {
                        layout.add(key);
                      } else {
                        layout.remove(key);
                      }
                    }),
                  ),
                FilledButton(
                  onPressed: () => Navigator.of(context).pop(layout),
                  child: const Text('Save layout'),
                ),
                TextButton(
                  onPressed: () => edit(() {
                    layout
                      ..clear()
                      ..addAll(labels.keys);
                  }),
                  child: const Text('Restore defaults'),
                ),
                TextButton(
                  onPressed: () => Navigator.of(context).pop(),
                  child: const Text('Cancel'),
                ),
              ],
            ),
          ),
        ),
      ),
    );
    if (!mounted || updated == null) return;
    final order = ['ACTION_ITEMS', ...updated];
    final key = widget.api.newIntent();
    final saved = await widget.session.canonicalRequest(
      (s) => widget.api.updateLayout(s, order, snapshot.defaultProperty, key),
    );
    if (saved == true && mounted) await load();
  }

  Widget panel(String code, DashboardSnapshot snapshot, ThemeData theme) =>
      switch (code) {
        'PORTFOLIO' => Card(
          child: Padding(
            padding: const EdgeInsets.all(16),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                breakdown(
                  'Properties by status',
                  snapshot.propertiesByStatus,
                  drill: true,
                ),
                const Divider(height: 28),
                breakdown('Authority reviews', snapshot.verification),
              ],
            ),
          ),
        ),

        'RENT' => ExpansionTile(
          title: const Text('Rent and deposits'),
          initiallyExpanded: true,
          children: [
            Align(
              alignment: Alignment.centerRight,
              child: TextButton.icon(
                icon: Icon(hide ? Icons.visibility : Icons.visibility_off),
                label: Text(hide ? 'Show amounts' : 'Hide amounts'),
                onPressed: () {
                  setState(() => hide = !hide);
                  unawaited(persist(widget.guide.mask(hide)));
                },
              ),
            ),
            for (final group in snapshot.money.entries.take(4))
              ListTile(
                title: Text(group.key),
                subtitle: Text(
                  hide
                      ? 'Amounts hidden'
                      : group.value.isEmpty
                      ? 'No amount reported'
                      : group.value.entries
                            .map(
                              (entry) => formatAmount(entry.key, entry.value),
                            )
                            .join('\n'),
                ),
              ),
            Padding(
              padding: const EdgeInsets.all(16),
              child: Text(snapshot.basis, style: theme.textTheme.bodySmall),
            ),
          ],
        ),

        'INSIGHTS' => ExpansionTile(
          title: const Text('Listings'),
          childrenPadding: const EdgeInsets.all(16),
          children: [
            breakdown('Listings by status', snapshot.listings, listings: true),
          ],
        ),
        'LEADS' => ExpansionTile(
          title: const Text('Sales and rental pipeline'),
          childrenPadding: const EdgeInsets.all(16),
          children: [breakdown('Pipeline', snapshot.pipeline)],
        ),
        'MAINTENANCE' => ExpansionTile(
          title: const Text('Operations'),
          childrenPadding: const EdgeInsets.all(16),
          children: [breakdown('Current activity', snapshot.operations)],
        ),

        'CALENDAR' => ExpansionTile(
          title: const Text('Next 14 days'),
          children: [
            if (snapshot.calendar.isEmpty)
              const ListTile(title: Text('No upcoming events in this period.')),
            for (final event in snapshot.calendar)
              ListTile(
                title: Text(event.title),
                subtitle: Text('${event.date} · ${displayWords(event.kind)}'),
              ),
          ],
        ),

        _ => ListTile(
          title: const Text('Short-let revenue · last 30 days'),
          subtitle: Text(
            hide
                ? 'Amounts hidden'
                : snapshot.money.values.last.isEmpty
                ? 'No amount reported'
                : snapshot.money.values.last.entries
                      .map((e) => formatAmount(e.key, e.value))
                      .join('\n'),
          ),
          trailing: IconButton(
            tooltip: hide ? 'Show amounts' : 'Hide amounts',
            onPressed: () {
              setState(() => hide = !hide);
              unawaited(persist(widget.guide.mask(hide)));
            },
            icon: Icon(hide ? Icons.visibility : Icons.visibility_off),
          ),
        ),
      };
  @override
  Widget build(BuildContext context) {
    final w = widget.session.current!;
    final theme = Theme.of(context);
    final palette = theme.colorScheme;
    final snapshot = data;
    return RefreshIndicator(
      onRefresh: personal
          ? load
          : () async {
              final id = widget.session.current!.id;
              await widget.session.chooseWorkspace();
              if (widget.session.signedIn) await widget.session.select(id);
            },
      child: ListView(
        physics: const AlwaysScrollableScrollPhysics(),
        padding: const EdgeInsets.fromLTRB(20, 8, 20, 36),
        children: [
          Row(
            children: [
              Expanded(
                child: Text(
                  personal ? 'My portfolio' : 'Business operations',
                  style: theme.textTheme.displaySmall,
                ),
              ),
              IconButton(
                tooltip: 'All tools',
                onPressed: widget.session.busy ? null : () => allTools(w),
                icon: const Icon(Icons.grid_view_outlined),
              ),
            ],
          ),
          Text(
            '${w.title} · ${displayWords(w.role)}',
            style: theme.textTheme.bodyLarge,
          ),
          const SizedBox(height: 18),
          walkthrough(w),
          if (warning != null) Text(warning!),
          Material(
            key: anchor,
            color: palette.primary,
            clipBehavior: Clip.antiAlias,
            shape: RoundedRectangleBorder(
              borderRadius: BorderRadius.circular(14),
              side: step == 'portfolio'
                  ? BorderSide(width: 4, color: palette.secondary)
                  : BorderSide.none,
            ),
            child: ListTile(
              contentPadding: const EdgeInsets.symmetric(
                horizontal: 18,
                vertical: 10,
              ),
              textColor: palette.onPrimary,
              iconColor: palette.onPrimary,
              leading: const Icon(Icons.apartment_outlined),
              title: const Text('Properties'),
              subtitle: Text(
                snapshot == null
                    ? 'Open portfolio'
                    : '${snapshot.properties} ${snapshot.properties == 1 ? 'property' : 'properties'} · ${snapshot.tenancies} active ${snapshot.tenancies == 1 ? 'tenancy' : 'tenancies'}',
              ),
              trailing: const Icon(Icons.arrow_forward),
              onTap: widget.session.busy ? null : () => open(),
            ),
          ),
          const SizedBox(height: 12),
          if (personal && widget.operations != null)
            Wrap(
              spacing: 8,
              runSpacing: 4,
              children: [
                for (final tool in OwnerTool.values)
                  ActionChip(
                    avatar: Icon(switch (tool) {
                      OwnerTool.listings => Icons.campaign_outlined,
                      OwnerTool.inquiries => Icons.question_answer_outlined,
                      OwnerTool.viewings => Icons.event_available_outlined,
                      OwnerTool.applications => Icons.person_search_outlined,
                      OwnerTool.agreements => Icons.draw_outlined,
                      OwnerTool.leases => Icons.description_outlined,
                      OwnerTool.stays => Icons.bed_outlined,
                      OwnerTool.maintenance =>
                        Icons.home_repair_service_outlined,
                    }, size: 18),
                    label: Text(tool.label),
                    onPressed: widget.session.busy
                        ? null
                        : () {
                            recent(switch (tool) {
                              OwnerTool.listings => WorkspaceTool.listings,
                              OwnerTool.inquiries => WorkspaceTool.inquiries,
                              OwnerTool.viewings => WorkspaceTool.viewings,
                              OwnerTool.applications =>
                                WorkspaceTool.applications,
                              OwnerTool.agreements => WorkspaceTool.agreements,
                              OwnerTool.leases => WorkspaceTool.tenancies,
                              OwnerTool.stays => WorkspaceTool.stays,
                              OwnerTool.maintenance =>
                                WorkspaceTool.maintenance,
                            });
                            widget.operations!(tool, null);
                          },
                  ),
                if (widget.reports != null)
                  ActionChip(
                    avatar: const Icon(Icons.insert_chart_outlined, size: 18),
                    label: const Text("Reports"),
                    onPressed: widget.session.busy
                        ? null
                        : () {
                            recent(WorkspaceTool.reports);
                            widget.reports!();
                          },
                  ),
              ],
            ),
          if (widget.professionals != null)
            ListTile(
              leading: const Icon(Icons.work_outline),
              title: const Text("Professionals"),
              subtitle: const Text("Find services and review quote requests"),
              trailing: const Icon(Icons.chevron_right),
              onTap: widget.session.busy
                  ? null
                  : () {
                      recent(WorkspaceTool.professionals);
                      widget.professionals!();
                    },
            ),
          if (personal && loading)
            const LinearProgressIndicator(semanticsLabel: 'Loading overview'),
          if (personal && !loading && snapshot == null)
            OutlinedButton(
              onPressed: load,
              child: const Text('Reload overview'),
            ),
          if (snapshot != null) ...[
            if (snapshot.actions.values.any((n) => n > 0)) ...[
              Text('Needs attention', style: theme.textTheme.titleLarge),
              for (final entry in snapshot.actions.entries.where(
                (e) => e.value > 0,
              ))
                ListTile(
                  contentPadding: EdgeInsets.zero,
                  title: Text(displayWords(entry.key)),
                  trailing: Text('${entry.value}'),
                ),
            ],
            for (final key in selected(snapshot))
              KeyedSubtree(
                key: ValueKey(key),
                child: panel(key, snapshot, theme),
              ),
            OutlinedButton.icon(
              onPressed: widget.session.busy ? null : () => customise(snapshot),
              label: const Text('Customise dashboard'),
              icon: const Icon(Icons.tune),
            ),
          ],
          if (!personal)
            CompanyPerformancePanel(
              api: widget.api,
              session: widget.session,
              workspace: w,
            ),
          if (widget.supply != null)
            ListTile(
              leading: const Icon(Icons.inventory_2_outlined),
              title: const Text('Orders and suppliers'),
              subtitle: const Text('Materials, artisans and equipment hire'),
              onTap: () {
                recent(WorkspaceTool.supply);
                widget.supply!();
              },
            ),
          if (widget.projects != null)
            ListTile(
              leading: const Icon(Icons.engineering_outlined),
              title: const Text('Construction projects'),
              subtitle: const Text('Spending ceilings and bills of quantities'),
              onTap: () {
                recent(WorkspaceTool.projects);
                widget.projects!();
              },
            ),
          if (widget.passports != null)
            ListTile(
              leading: const Icon(Icons.menu_book_outlined),
              title: const Text('Property passports'),
              subtitle: const Text('Records, access and legal review'),
              onTap: () {
                recent(WorkspaceTool.passports);
                widget.passports!();
              },
            ),
          if (widget.inbox != null)
            ListTile(
              leading: const Icon(Icons.forum_outlined),
              title: const Text('Customer inbox'),
              subtitle: const Text('Conversations, calls and reviews'),
              onTap: () {
                recent(WorkspaceTool.inbox);
                widget.inbox!();
              },
            ),
          if (!personal && widget.authority != null)
            ListTile(
              leading: const Icon(Icons.fact_check_outlined),
              title: const Text('My authority'),
              subtitle: const Text('Company access, limits and approvals'),
              onTap: () {
                recent(WorkspaceTool.authority);
                widget.authority!();
              },
            ),
          if (!personal && w.role == 'REPRESENTATIVE')
            ListTile(
              leading: const Icon(Icons.manage_accounts_outlined),
              title: const Text('Team and access'),
              subtitle: const Text('Employees, roles and invitations'),
              onTap: () {
                recent(WorkspaceTool.team);
                widget.team();
              },
            ),
          if (!personal)
            ListTile(
              leading: const Icon(Icons.groups_outlined),
              title: const Text('Organisation'),
              subtitle: const Text('Role and membership'),
              onTap: () => widget.session.open(Area.organisation),
            ),
          ListTile(
            leading: const Icon(Icons.verified_user_outlined),
            title: Text(
              personal ? 'Identity verification' : 'Company verification',
            ),
            subtitle: Text(displayWords(snapshot?.identity ?? w.verification)),
            onTap: () => widget.session.open(Area.verification),
          ),
          ListTile(
            leading: const Icon(Icons.settings_outlined),
            title: const Text('Account and settings'),
            onTap: widget.settings,
          ),
        ],
      ),
    );
  }
}

String formatAmount(String currency, int minor) {
  final places = NumberFormat.currency(
    name: currency,
    locale: 'en_NG',
  ).decimalDigits!;
  final digits = minor.abs().toString().padLeft(places + 1, '0');
  final split = digits.length - places;
  final units = NumberFormat.decimalPattern(
    'en_NG',
  ).format(int.parse(digits.substring(0, split)));
  return '${minor < 0 ? '-' : ''}$currency $units${places == 0 ? '' : '.${digits.substring(split)}'}';
}
