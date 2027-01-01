import 'package:flutter/material.dart';
import 'gateway.dart';
import 'models.dart';
import 'session_controller.dart';

class StockBrowser extends StatefulWidget {
  const StockBrowser({
    super.key,
    required this.api,
    required this.session,
    required this.property,
  });
  final Gateway api;
  final SessionController session;
  final PropertyDetails property;
  @override
  State<StockBrowser> createState() => _StockBrowserState();
}

class _StockBrowserState extends State<StockBrowser> {
  final search = TextEditingController(), branch = TextEditingController();
  String state = '', applied = '', branchId = '', filter = '';
  int offset = 0;
  StockGroup? group;
  StockReport? data;
  bool busy = false, failed = false;
  @override
  void dispose() {
    search.dispose();
    branch.dispose();
    super.dispose();
  }

  Future<void> read(StockGroup next, {int page = 0, bool apply = false}) async {
    final session = widget.session, w = session.current;
    if (busy ||
        session.busy ||
        w == null ||
        session.scope?.details != widget.property) {
      return;
    }
    if (group != next) {
      search.clear();
      branch.clear();
      state = applied = branchId = filter = '';
    }
    if (apply) {
      applied = search.text.trim();
      branchId = branch.text.trim();
      filter = state;
    }
    setState(() {
      busy = true;
      failed = false;
      group = next;
      data = null;
      offset = page;
    });
    final result = await session.scopedRequest(
      w,
      (s) => widget.api.stock(
        s,
        widget.property,
        next,
        offset: page,
        query: applied,
        state: filter,
        branch: branchId,
      ),
    );
    if (!mounted ||
        session.current != w ||
        session.scope?.details != widget.property) {
      return;
    }
    setState(() {
      busy = false;
      data = result;
      failed = result == null;
    });
  }

  String label(String s) => s.toLowerCase().replaceAll('_', ' ');
  @override
  Widget build(BuildContext context) {
    final blocked = busy || widget.session.busy;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        const SizedBox(height: 12),
        Text(
          'Explore the property',
          style: Theme.of(context).textTheme.titleMedium,
        ),
        Wrap(
          spacing: 6,
          children: [
            for (final g in StockGroup.values)
              ChoiceChip(
                label: Text(g.title),
                selected: g == group,
                onSelected: blocked ? null : (_) => read(g),
              ),
          ],
        ),
        if (group != null && group != StockGroup.summary) ...[
          TextField(
            controller: search,
            enabled: !blocked,
            decoration: const InputDecoration(
              labelText: 'Name or code',
              prefixIcon: Icon(Icons.search),
            ),
          ),
          const SizedBox(height: 12),
          DropdownButtonFormField<String>(
            key: ValueKey(group),
            initialValue: state,
            decoration: const InputDecoration(labelText: 'Record status'),
            items: [
              for (final v in [
                '',
                'DRAFT',
                'ACTIVE',
                'INACTIVE',
                'ARCHIVED',
                'RETIRED',
              ])
                DropdownMenuItem(
                  value: v,
                  child: Text(v.isEmpty ? 'Any status' : label(v)),
                ),
            ],
            onChanged: blocked ? null : (v) => setState(() => state = v ?? ''),
          ),
          const SizedBox(height: 12),
          TextField(
            controller: branch,
            enabled: !blocked,
            decoration: const InputDecoration(
              labelText: 'Branch reference (optional)',
            ),
          ),
          FilledButton(
            onPressed: blocked ? null : () => read(group!, apply: true),
            child: const Text('Apply filters'),
          ),
        ],
        if (busy) const LinearProgressIndicator(),
        if (failed) ...[
          const Text(
            'Could not confirm access or load these records. Check the filters and your permissions.',
          ),
          OutlinedButton(
            onPressed: blocked ? null : () => read(group!, page: offset),
            child: const Text('Try again'),
          ),
        ],
        if (data case final row?) ...[
          if (group == StockGroup.summary) ...[
            Semantics(
              liveRegion: true,
              child: Text(
                '${row.visible} visible records',
                style: Theme.of(context).textTheme.titleLarge,
              ),
            ),
            const Text(
              'Includes the property and any linked portfolios you can see.',
            ),
            for (final entry in row.counts.entries)
              ListTile(
                contentPadding: EdgeInsets.zero,
                title: Text(label(entry.key)),
                trailing: Text(
                  '${row.active[entry.key] ?? 0} active / ${entry.value}',
                ),
              ),
            Text(
              row.states.entries
                  .map((e) => '${e.value} ${label(e.key)}')
                  .join(' · '),
            ),
            TextButton(
              onPressed: blocked ? null : () => read(group!),
              child: const Text('Refresh summary'),
            ),
          ] else ...[
            Semantics(
              liveRegion: true,
              child: Text(
                'Page ${offset ~/ InventoryPage.size + 1} · ${[applied, filter, branchId].where((s) => s.isNotEmpty).join(" · ")}',
              ),
            ),
            if (row.items.isEmpty)
              const Text('No visible matches on this page.'),
            for (final node in row.items)
              ListTile(
                contentPadding: EdgeInsets.zero,
                title: Text(node.name),
                subtitle: Text(label(node.state)),
              ),
            Wrap(
              children: [
                TextButton(
                  onPressed: blocked || offset == 0
                      ? null
                      : () => read(group!, page: offset - InventoryPage.size),
                  child: const Text('Previous results'),
                ),
                TextButton(
                  onPressed: blocked || offset >= InventoryPage.maxOffset
                      ? null
                      : () => read(group!, page: offset + InventoryPage.size),
                  child: const Text('Next results'),
                ),
              ],
            ),
            const Text('Some pages can be empty when access is restricted.'),
          ],
        ],
      ],
    );
  }
}
