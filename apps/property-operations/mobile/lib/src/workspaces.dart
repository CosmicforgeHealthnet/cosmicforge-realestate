import 'package:flutter/material.dart';
import 'models.dart';
import 'gateway.dart';
import 'stock_browser.dart';
import 'session_controller.dart';

class WorkspacePicker extends StatelessWidget {
  const WorkspacePicker({super.key, required this.session});
  final SessionController session;

  @override
  Widget build(BuildContext context) {
    final text = Theme.of(context).textTheme;
    return ListView(
      padding: const EdgeInsets.fromLTRB(20, 24, 20, 36),
      children: [
        Text('Choose a workspace', style: text.headlineMedium),
        if (session.linked)
          const Text(
            'Sign-ins linked. Choose an active workspace to continue.',
          ),
        const SizedBox(height: 8),
        Text(
          session.destination == null
              ? 'Each workspace has its own records and permissions.'
              : 'Select the highlighted workspace to continue.',
          style: text.bodyMedium,
        ),
        const SizedBox(height: 20),
        if (session.workspaces.isEmpty && !session.busy)
          Card(
            child: Padding(
              padding: const EdgeInsets.all(20),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    session.problem == null
                        ? 'No active workspaces'
                        : 'Workspaces unavailable',
                    style: text.titleMedium,
                  ),
                  if (session.problem == null)
                    const Text(
                      'Only verified workspaces with active membership appear here.',
                    ),
                  TextButton.icon(
                    onPressed: session.chooseWorkspace,
                    icon: const Icon(Icons.refresh),
                    label: const Text('Refresh'),
                  ),
                ],
              ),
            ),
          ),
        for (final w in session.workspaces) ...[
          Card(
            child: ListTile(
              contentPadding: const EdgeInsets.symmetric(
                horizontal: 16,
                vertical: 8,
              ),
              selected: session.destination?.workspaceId == w.id,
              selectedTileColor: Theme.of(context).colorScheme.primaryContainer,
              enabled: w.active && !session.busy,
              leading: Icon(
                w.kind == WorkspaceKind.individual
                    ? Icons.home_outlined
                    : Icons.business_rounded,
              ),
              title: Text(w.title),
              subtitle: Text(
                '${w.kind.label} · ${w.role.toLowerCase()}${w.active ? '' : ' · ${w.status}'}',
              ),
              trailing: Icon(
                session.destination?.workspaceId == w.id
                    ? Icons.link
                    : Icons.chevron_right,
              ),
              onTap: () => session.select(w.id),
            ),
          ),
          const SizedBox(height: 12),
        ],
        const SizedBox(height: 12),
        if (session.canAttach)
          OutlinedButton.icon(
            onPressed: session.busy ? null : session.startAttach,
            icon: const Icon(Icons.link),
            label: const Text('Link my other sign-in'),
          ),
        const SizedBox(height: 12),
        Text('Add a workspace', style: text.titleMedium),
        const SizedBox(height: 8),
        for (final option in [
          Enrollment.personal,
          Enrollment.organisation,
          Enrollment.invitation,
        ])
          ListTile(
            enabled: !session.busy,
            leading: Icon(switch (option) {
              Enrollment.personal => Icons.person_add_alt,
              Enrollment.organisation => Icons.add_business_outlined,
              _ => Icons.mark_email_unread_outlined,
            }),
            title: Text(option.label),
            subtitle: session.supports(option)
                ? null
                : const Text('Requirements only · connection pending'),
            trailing: const Icon(Icons.chevron_right),
            onTap: () => session.configure(option),
          ),
      ],
    );
  }
}

class WorkspacePanel extends StatelessWidget {
  final Gateway? api;
  const WorkspacePanel({
    this.api,
    super.key,
    required this.session,
    required this.theme,
    required this.onTheme,
  });
  final SessionController session;
  final ThemeMode theme;
  final ValueChanged<ThemeMode> onTheme;

  @override
  Widget build(BuildContext context) {
    final w = session.current!;
    final palette = Theme.of(context).colorScheme;
    final text = Theme.of(context).textTheme;
    final business = w.kind == WorkspaceKind.business;
    if (session.area == Area.properties) {
      return PropertyPanel(session: session, api: api);
    }
    return ListView(
      key: ValueKey(session.area),
      padding: const EdgeInsets.fromLTRB(20, 24, 20, 32),
      children: [
        if (session.area == Area.dashboard) ...[
          Container(
            padding: const EdgeInsets.all(22),
            decoration: BoxDecoration(
              borderRadius: BorderRadius.circular(20),
              gradient: LinearGradient(
                colors: [
                  palette.primary,
                  Color.lerp(palette.primary, palette.onSurface, .23)!,
                ],
              ),
            ),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Row(
                  children: [
                    Icon(
                      business ? Icons.business_rounded : Icons.home_outlined,
                      color: palette.onPrimary,
                    ),
                    const SizedBox(width: 8),
                    Expanded(
                      child: Text(
                        '${w.kind.label} workspace',
                        style: text.labelLarge?.copyWith(
                          color: palette.onPrimary,
                        ),
                      ),
                    ),
                  ],
                ),
                const SizedBox(height: 22),
                Text(
                  w.title,
                  style: text.headlineMedium?.copyWith(
                    color: palette.onPrimary,
                  ),
                ),
                const SizedBox(height: 8),
                Text(
                  'Your role · ${w.role.toLowerCase()}',
                  style: text.bodyMedium?.copyWith(color: palette.onPrimary),
                ),
              ],
            ),
          ),
          const SizedBox(height: 24),
          Text(
            business ? 'Business operations' : 'My portfolio',
            style: text.titleLarge,
          ),
          const SizedBox(height: 12),
          for (final item in Area.values.where(
            (a) => a != Area.dashboard && w.allows(a),
          )) ...[
            Card(
              child: ListTile(
                enabled: !session.busy,
                leading: Icon(switch (item) {
                  Area.properties => Icons.apartment_rounded,
                  Area.organisation => Icons.badge_outlined,
                  Area.verification => Icons.verified_user_outlined,
                  _ => Icons.tune_rounded,
                }, color: palette.primary),
                title: Text(item.label),
                subtitle: Text(switch (item) {
                  Area.properties => 'Records shared with this workspace',
                  Area.organisation => 'My role and access',
                  Area.verification =>
                    business
                        ? 'Legal party verification'
                        : 'Personal verification',
                  _ => 'Appearance and session',
                }),
                trailing: const Icon(Icons.chevron_right),
                onTap: () => session.open(item),
              ),
            ),
            const SizedBox(height: 12),
          ],
        ] else ...[
          Text(session.area.label, style: text.headlineMedium),
          const SizedBox(height: 6),
          Text(w.title, style: text.titleMedium),
          const SizedBox(height: 24),
          if (session.area == Area.settings) ...[
            if (session.accountStatus case final account?) ...[
              Text('Linked sign-ins', style: text.titleMedium),
              for (final origin in account.origins) Text(origin.label),
              const SizedBox(height: 8),
              Text('Account revision ${account.version}'),
              const SizedBox(height: 16),
            ] else if (!session.busy)
              TextButton(
                onPressed: () => session.open(Area.settings),
                child: const Text('Reload linked sign-ins'),
              ),
            DropdownButtonFormField<ThemeMode>(
              initialValue: theme,
              decoration: const InputDecoration(labelText: 'Appearance'),
              items: const [
                DropdownMenuItem(
                  value: ThemeMode.system,
                  child: Text('System'),
                ),
                DropdownMenuItem(value: ThemeMode.light, child: Text('Light')),
                DropdownMenuItem(value: ThemeMode.dark, child: Text('Dark')),
              ],
              onChanged: (s) {
                if (s != null) onTheme(s);
              },
            ),
            const SizedBox(height: 22),
            const Text(
              'Search and draft data are cleared when you leave this workspace.',
            ),
            const SizedBox(height: 14),
            OutlinedButton(
              onPressed: session.logout,
              child: const Text('Sign out on this device'),
            ),
          ] else if (session.area == Area.organisation) ...[
            Text('Your role', style: text.titleMedium),
            Text(w.role),
            const SizedBox(height: 12),
            Text('Membership revision', style: text.titleMedium),
            Text(w.membershipVersion.toString()),
            const SizedBox(height: 18),
            const Text(
              'Property grants and approvals are checked separately for each operation.',
            ),
          ] else if (session.area == Area.verification) ...[
            Text(
              business ? 'Business legal party' : 'Individual legal party',
              style: text.titleMedium,
            ),
            Text(w.verification),
            const SizedBox(height: 18),
            const Text(
              'Property title and payment approvals require their own checks.',
            ),
          ],
        ],
      ],
    );
  }
}

class _BusinessInventory extends StatelessWidget {
  const _BusinessInventory({required this.session});
  final SessionController session;

  @override
  Widget build(BuildContext context) {
    final page = session.scope!.inventory;
    if (page == null) {
      return Padding(
        padding: const EdgeInsets.only(top: 16),
        child: OutlinedButton(
          onPressed: session.busy ? null : () => session.readInventory(),
          child: const Text('View inventory'),
        ),
      );
    }
    // A linked item may be out of scope or on another page. Avoid fetching
    // extra nodes or exposing the source identifiers in those cases.
    final names = {for (final node in page.nodes) node.id: node.name};
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        const Divider(height: 32),
        Text(
          'Property inventory',
          style: Theme.of(context).textTheme.titleMedium,
        ),
        Semantics(
          liveRegion: true,
          child: Text('Page ${page.offset ~/ InventoryPage.size + 1}'),
        ),
        Wrap(
          spacing: 8,
          children: [
            OutlinedButton(
              onPressed: session.busy || !page.hasPrevious
                  ? null
                  : () => session.readInventory(
                      offset: page.offset - InventoryPage.size,
                    ),
              child: const Text('Previous page'),
            ),
            OutlinedButton(
              onPressed: session.busy || !page.hasNext
                  ? null
                  : () => session.readInventory(
                      offset: page.offset + InventoryPage.size,
                    ),
              child: const Text('Next page'),
            ),
          ],
        ),
        if (page.nodes.isEmpty) const Text('No inventory on this page.'),
        for (final node in page.nodes)
          ListTile(
            contentPadding: EdgeInsets.zero,
            title: Text(node.name),
            subtitle: Text(
              [
                '${node.kind.replaceAll('_', ' ')} \u00b7 ${node.state}',
                if (names[node.parentId] case final parent?) 'In $parent',
                if (names[node.roomTypeId] case final type?) 'Room type $type',
              ].join('\n'),
            ),
          ),
      ],
    );
  }
}

class PropertyPanel extends StatelessWidget {
  final Gateway? api;
  const PropertyPanel({super.key, required this.session, this.api});
  final SessionController session;
  @override
  Widget build(BuildContext context) {
    final text = Theme.of(context).textTheme;
    final scope = session.scope!;
    final all = scope.properties;
    final selected = scope.selected;
    if (selected != null) {
      return ListView(
        padding: const EdgeInsets.all(22),
        children: [
          Text('Property record', style: text.headlineMedium),
          const SizedBox(height: 18),
          Text('Property ID', style: text.labelLarge),
          SelectableText(selected.id),
          const SizedBox(height: 16),
          Text('Status', style: text.labelLarge),
          Text(selected.status),
          const SizedBox(height: 16),
          Text('Revision', style: text.labelLarge),
          Text(selected.version.toString()),
          if (scope.details case final record?) ...[
            const Divider(height: 40),
            Text(record.title, style: text.headlineSmall),
            Text('${record.kind.label} record · Revision ${record.version}'),
            const SizedBox(height: 16),
            Text('Source status', style: text.labelLarge),
            Text(record.status),
            const SizedBox(height: 16),
            Text('Time zone', style: text.labelLarge),
            Text(record.timezone),
            if (record.kind == WorkspaceKind.individual) ...[
              const SizedBox(height: 16),
              Text('Category and type', style: text.labelLarge),
              Text('${record.category} · ${record.propertyType}'),
            ] else ...[
              const SizedBox(height: 16),
              Text('Property verification', style: text.labelLarge),
              Text(record.verification!),
              if (session.supportsInventory)
                _BusinessInventory(session: session),
              if (api != null)
                StockBrowser(
                  key: ObjectKey(record),
                  api: api!,
                  session: session,
                  property: record,
                ),
            ],
          ],
          const SizedBox(height: 20),
          FilledButton(
            onPressed: session.busy ? null : session.readDetails,
            child: Text(
              scope.details == null
                  ? 'View property details'
                  : 'Refresh details',
            ),
          ),
          const SizedBox(height: 10),
          OutlinedButton(
            onPressed: () => session.open(Area.properties),
            child: const Text('All properties'),
          ),
        ],
      );
    }
    final query = scope.query.trim().toLowerCase();
    final shown =
        all
            ?.where(
              (item) =>
                  item.id.contains(query) ||
                  item.status.toLowerCase().contains(query),
            )
            .toList() ??
        [];
    return ListView(
      padding: const EdgeInsets.all(20),
      children: [
        Text('Properties', style: text.headlineMedium),
        Text(session.current!.title, style: text.bodyLarge),
        const SizedBox(height: 20),
        if (session.propertyOrigin != null) PropertyImport(session: session),
        if (all != null && all.isNotEmpty) ...[
          TextFormField(
            initialValue: scope.query,
            onChanged: session.search,
            autocorrect: false,
            enableSuggestions: false,
            decoration: const InputDecoration(
              labelText: 'Find by property ID or status',
              prefixIcon: Icon(Icons.search),
            ),
          ),
          const SizedBox(height: 16),
          Text(
            '${shown.length} of ${all.length} records',
            style: text.labelMedium,
          ),
          const SizedBox(height: 12),
          for (final item in shown) ...[
            Card(
              child: ListTile(
                enabled: !session.busy,
                leading: const Icon(Icons.apartment_outlined),
                title: Text(item.id),
                subtitle: Text('${item.status} · Revision ${item.version}'),
                onTap: () => session.readProperty(item.id),
                trailing: const Icon(Icons.chevron_right),
              ),
            ),
            const SizedBox(height: 10),
          ],
        ] else if (all != null)
          const Text('No properties are available in this workspace.'),
        if (!session.busy)
          OutlinedButton.icon(
            onPressed: () => session.open(Area.properties),
            icon: const Icon(Icons.refresh),
            label: const Text('Refresh properties'),
          ),
      ],
    );
  }
}

/// Keep the draft in the owning workspace widget. No modal navigation stack
/// can outlive a session or retain a previous property's source identifier.
class PropertyImport extends StatefulWidget {
  const PropertyImport({super.key, required this.session});
  final SessionController session;
  @override
  State<PropertyImport> createState() => _PropertyImportState();
}

class _PropertyImportState extends State<PropertyImport> {
  bool entering = false, confirmed = false;
  final value = TextEditingController();
  @override
  void dispose() {
    value.dispose();
    super.dispose();
  }

  void reset() {
    value.clear();
    setState(() {
      entering = false;
      confirmed = false;
    });
  }

  @override
  Widget build(BuildContext context) {
    final state = widget.session;
    if (!entering) {
      return Padding(
        padding: const EdgeInsets.only(bottom: 16),
        child: OutlinedButton.icon(
          onPressed: state.busy ? null : () => setState(() => entering = true),
          icon: const Icon(Icons.add),
          label: const Text('Import an existing property'),
        ),
      );
    }
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Text(
          'Use the property ID from ${state.propertyOrigin!.label}. Authority will be checked against this workspace.',
        ),
        const SizedBox(height: 12),
        TextField(
          controller: value,
          autocorrect: false,
          enableSuggestions: false,
          decoration: const InputDecoration(labelText: 'Source property ID'),
          onChanged: (_) => setState(() => confirmed = false),
        ),
        CheckboxListTile(
          contentPadding: EdgeInsets.zero,
          controlAffinity: ListTileControlAffinity.leading,
          title: const Text('Import this record into the current workspace.'),
          value: confirmed,
          onChanged: state.busy || !uuidV7.hasMatch(value.text.trim())
              ? null
              : (v) => setState(() => confirmed = v == true),
        ),
        FilledButton(
          onPressed: state.busy || !confirmed
              ? null
              : () {
                  final input = value.text;
                  reset();
                  state.importProperty(input, confirmed: true);
                },
          child: const Text('Check authority and import'),
        ),
        TextButton(onPressed: reset, child: const Text('Cancel')),
      ],
    );
  }
}
