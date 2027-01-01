import 'package:flutter/material.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'tools.dart';

class ToolSheet extends StatefulWidget {
  const ToolSheet({
    super.key,
    required this.prefix,
    required this.store,
    required this.enabled,
  });
  final String prefix;
  final SharedPreferences store;
  final Iterable<WorkspaceTool> enabled;
  @override
  State<ToolSheet> createState() => _ToolSheetState();
}

class _ToolSheetState extends State<ToolSheet> {
  late final pinned =
      widget.store.getStringList('${widget.prefix}.tools.pins')?.toSet() ??
      <String>{};
  late final recent =
      widget.store.getStringList('${widget.prefix}.tools.recent') ?? [];
  String query = '';
  bool failed = false, saving = false;
  Future<void> pin(WorkspaceTool tool) async {
    if (saving) return;
    final next = {...pinned};
    if (!next.remove(tool.name)) next.add(tool.name);
    setState(() {
      saving = true;
      failed = false;
    });
    try {
      final success = await widget.store.setStringList(
        '${widget.prefix}.tools.pins',
        next.toList(),
      );
      if (!mounted) return;
      if (success) {
        pinned
          ..clear()
          ..addAll(next);
      } else {
        failed = true;
      }
    } catch (_) {
      failed = true;
    } finally {
      if (mounted) setState(() => saving = false);
    }
  }

  IconData icon(WorkspaceTool tool) => switch (tool) {
    WorkspaceTool.portfolio => Icons.apartment_outlined,
    WorkspaceTool.listings => Icons.campaign_outlined,
    WorkspaceTool.inquiries => Icons.question_answer_outlined,
    WorkspaceTool.viewings => Icons.event_available_outlined,
    WorkspaceTool.agreements => Icons.draw_outlined,
    WorkspaceTool.applications => Icons.person_search_outlined,
    WorkspaceTool.tenancies => Icons.description_outlined,
    WorkspaceTool.maintenance => Icons.home_repair_service_outlined,
    WorkspaceTool.stays => Icons.bed_outlined,
    WorkspaceTool.reports => Icons.analytics_outlined,
    WorkspaceTool.professionals => Icons.work_outline,
    WorkspaceTool.settings => Icons.settings_outlined,
    WorkspaceTool.disputes => Icons.gavel_outlined,
    WorkspaceTool.managers => Icons.manage_accounts_outlined,
    WorkspaceTool.rights => Icons.people_outline,
    WorkspaceTool.transfers => Icons.swap_horiz_outlined,
    WorkspaceTool.sales => Icons.sell_outlined,
    WorkspaceTool.claims => Icons.real_estate_agent_outlined,
    WorkspaceTool.supply => Icons.inventory_2_outlined,
    WorkspaceTool.projects => Icons.engineering_outlined,
    WorkspaceTool.passports => Icons.menu_book_outlined,
    WorkspaceTool.inbox => Icons.forum_outlined,
    WorkspaceTool.inventory => Icons.account_tree_outlined,
    WorkspaceTool.offers => Icons.storefront_outlined,
    WorkspaceTool.authority => Icons.fact_check_outlined,
    WorkspaceTool.team => Icons.manage_accounts_outlined,
    WorkspaceTool.help => Icons.help_outline,
  };
  List<Widget> group(String name, Iterable<WorkspaceTool> values) {
    if (values.isEmpty) return [];
    return [
      Semantics(
        header: true,
        child: Padding(
          padding: const EdgeInsets.fromLTRB(16, 16, 16, 6),
          child: Text(name, style: Theme.of(context).textTheme.labelLarge),
        ),
      ),
      for (final tool in values)
        ListTile(
          leading: Icon(icon(tool)),
          title: Text(tool.title),
          subtitle: Text(tool.detail),
          onTap: () => Navigator.of(context).pop(tool),
          trailing: IconButton(
            tooltip:
                '${pinned.contains(tool.name) ? "Unpin" : "Pin"} ${tool.title}',
            onPressed: saving ? null : () => pin(tool),
            icon: Icon(
              pinned.contains(tool.name)
                  ? Icons.push_pin
                  : Icons.push_pin_outlined,
            ),
          ),
        ),
    ];
  }

  @override
  Widget build(BuildContext context) {
    final terms = query.trim().toLowerCase().split(RegExp(r'\s+'));
    final choices = widget.enabled.where((tool) {
      final source = '${tool.title} ${tool.detail} ${tool.keywords}'
          .toLowerCase();
      return terms.every(source.contains);
    }).toList();
    final previous =
        choices
            .where((t) => !pinned.contains(t.name) && recent.contains(t.name))
            .toList()
          ..sort(
            (a, b) => recent.indexOf(a.name).compareTo(recent.indexOf(b.name)),
          );
    return SafeArea(
      child: Padding(
        padding: EdgeInsets.only(
          bottom: MediaQuery.viewInsetsOf(context).bottom,
        ),
        child: FractionallySizedBox(
          heightFactor: .94,
          child: ListView(
            padding: const EdgeInsets.fromLTRB(4, 4, 4, 18),
            keyboardDismissBehavior: ScrollViewKeyboardDismissBehavior.onDrag,
            children: [
              ListTile(
                title: Text(
                  'All tools',
                  style: Theme.of(context).textTheme.headlineSmall,
                ),
                trailing: IconButton(
                  tooltip: 'Close tools',
                  icon: const Icon(Icons.close),
                  onPressed: () => Navigator.pop(context),
                ),
              ),
              Padding(
                padding: const EdgeInsets.symmetric(horizontal: 14),
                child: TextField(
                  textInputAction: TextInputAction.search,
                  decoration: const InputDecoration(
                    labelText: 'Search tools and tasks',
                    prefixIcon: Icon(Icons.search),
                  ),
                  onChanged: (v) => setState(() => query = v),
                  onSubmitted: (_) {
                    if (choices.length == 1) {
                      Navigator.pop(context, choices.single);
                    }
                  },
                ),
              ),
              if (failed)
                const Text('Could not save your pinned tools on this device.'),
              if (choices.isEmpty)
                const Padding(
                  padding: EdgeInsets.all(18),
                  child: Text('No tools match. Try another word.'),
                ),
              ...group('Pinned', choices.where((t) => pinned.contains(t.name))),
              ...group('Recent', previous),
              ...group(
                'Tools',
                choices.where(
                  (t) => !pinned.contains(t.name) && !recent.contains(t.name),
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}
