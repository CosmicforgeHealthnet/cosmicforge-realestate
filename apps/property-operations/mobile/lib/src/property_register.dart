import 'dart:convert';
import 'package:flutter/material.dart';
import 'gateway.dart';
import 'owner_operations.dart' show UtilityLedger, ServiceCharges;
import 'models.dart';
import 'portfolio_home.dart';
import 'session_controller.dart';

part 'utility_accounts.dart';
part 'facilities.dart';

enum _View {
  info,
  utilities,
  charges,
  facilities,
  edit,
  units,
  add,
  change,
  retire,
  archive,
  history,
}

class PropertyRegisterPanel extends StatefulWidget {
  const PropertyRegisterPanel({
    super.key,
    this.picking,
    required this.id,
    required this.session,
    required this.api,
    required this.close,
  });
  final ValueChanged<bool>? picking;
  final String id;
  final SessionController session;
  final Gateway api;
  final VoidCallback close;
  @override
  State<PropertyRegisterPanel> createState() => _RegisterState();
}

class _RegisterState extends State<PropertyRegisterPanel> {
  _View view = _View.info;
  PropertyProfile? profile;
  OwnerPage<PropertyEvent>? events;
  List<OwnerUnit>? units;
  OwnerUnit? selected;
  int shown = 20;
  VoidCallback? cancelTransfer;
  bool busy = false, archived = false;
  String unitType = 'UNIT';
  String? error, intent, fingerprint;
  final values = <String, TextEditingController>{};
  Gateway get api => widget.api;
  String get id => widget.id;
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) load();
    });
  }

  @override
  void dispose() {
    clear();
    super.dispose();
  }

  void transferChanged(VoidCallback? cancel) {
    if (mounted) setState(() => cancelTransfer = cancel);
  }

  void clear() {
    for (final c in values.values) {
      c.dispose();
    }
    values.clear();
  }

  Future<T?> action<T>(Future<T> Function(Session) task) async {
    if (busy || !mounted) return null;
    setState(() {
      busy = true;
      error = null;
    });
    await widget.session.waitUntilIdle();
    if (!mounted) return null;
    final result = await widget.session.workspaceRequest(task);
    if (!mounted) return null;
    setState(() => busy = false);
    return result;
  }

  PropertyDetails? registered;

  Future<void> register() async {
    final workspace = widget.session.current;
    if (workspace == null ||
        workspace.kind != WorkspaceKind.individual ||
        workspace.role != 'OWNER' ||
        busy) {
      return;
    }
    setState(() {
      busy = true;
      registered = null;
    });
    final result = await widget.session.scopedRequest(workspace, (s) async {
      final mapped = await api.importProperty(s, Origin.owner, id);
      if (mapped.status != 'VERIFIED') {
        throw Problem.denied;
      }
      final source = await api.details(s, WorkspaceKind.individual, mapped.id);
      if (source.sourceId != id) {
        throw Problem.contract;
      }
      return source;
    }, write: true);
    if (mounted) {
      setState(() {
        busy = false;
        registered = result;
      });
    }
  }

  Future<void> load() async {
    final data = await action((s) => api.propertyDetails(s, id));
    if (data != null) {
      setState(() => profile = data);
    }
  }

  void show(_View next, [OwnerUnit? unit]) {
    setState(() {
      view = next;
      selected = unit;
      error = null;
      unitType = 'UNIT';
      shown = 20;
      clear();
    });
  }

  String keyFor(Object data) {
    final hash = jsonEncode([id, view.name, data]);
    if (fingerprint != hash) {
      intent = api.newIntent();
      fingerprint = hash;
    }
    return intent!;
  }

  Future<void> list() async {
    show(_View.units);
    setState(() => units = null);
    final data = await action((s) => api.units(s, id, archived));
    if (data != null) {
      setState(() => units = data);
    }
  }

  Future<void> history([String? next]) async {
    show(_View.history);
    final page = await action((s) => api.propertyHistory(s, id, next));
    if (page != null) {
      setState(() => events = page);
    }
  }

  bool get editing => view == _View.edit;
  bool get closing => view == _View.retire || view == _View.archive;
  bool get editable => profile?.status != 'ARCHIVED';
  String text(String key) => values[key]?.text.trim() ?? '';
  Future<void> save() async {
    final current = profile!;
    final unit = selected;
    final numbers = <String, int>{};
    if (!closing) {
      if (text('title').length < (editing ? 3 : 1)) {
        setState(() => error = 'Enter a valid name.');
        return;
      }
      for (final name in dimensions) {
        if (text(name).isEmpty) continue;
        final number = int.tryParse(text(name));
        final range = switch (name) {
          'floor_number' => (-10, 300),
          'year_built' => (1600, 2200),
          'floor_area_sqm' => (1, editing ? 100000000 : 10000000),
          _ => (0, editing ? 500 : 100),
        };
        if (number == null || number < range.$1 || number > range.$2) {
          setState(
            () => error =
                '${displayWords(name)} must be between ${range.$1} and ${range.$2}.',
          );
          return;
        }
        numbers[name] = number;
      }
    }
    if (editing || view == _View.archive) {
      if (!editing && text('reason').length < 3) {
        setState(() => error = 'Give a reason for archiving.');
        return;
      }
      final data = await action(
        (s) => editing
            ? api.updateProfile(s, current, {
                'title': text('title'),
                'description': text('description'),
                ...numbers,
              })
            : api.archiveProperty(
                s,
                id,
                text('reason'),
                keyFor(text('reason')),
              ),
      );
      if (data != null) {
        profile = data;
        events = null;
        show(_View.info);
      }
      return;
    }
    final adding = view == _View.add;
    final draft = <String, dynamic>{
      if (adding) ...{'unit_type': unitType, 'parent_unit_id': ?unit?.id},
      'label': closing ? unit!.label : text('title'),
      if (closing) 'status': 'ARCHIVED',
      ...numbers,
    };
    final data = await action(
      (s) => api.saveUnit(
        s,
        id,
        draft,
        unit: adding ? null : unit,
        intent: adding ? keyFor(draft) : null,
      ),
    );
    if (data != null) {
      intent = null;
      fingerprint = null;
      events = null;
      await list();
    }
  }

  List<String> get dimensions => [
    'bedrooms',
    'bathrooms',
    'floor_area_sqm',
    editing ? 'year_built' : 'floor_number',
  ];
  Widget field(
    String name,
    String label, {
    String? value,
    int? max,
    bool integer = false,
  }) => Padding(
    padding: const EdgeInsets.only(bottom: 14),
    child: TextField(
      key: ValueKey(name),
      controller: values.putIfAbsent(
        name,
        () => TextEditingController(text: value),
      ),
      keyboardType: integer
          ? const TextInputType.numberWithOptions(signed: true)
          : TextInputType.text,
      maxLength: max,
      maxLines: name == 'description' ? 5 : 1,
      decoration: InputDecoration(labelText: label),
    ),
  );
  List<Widget> edit(PropertyProfile row) {
    final unit = view == _View.change ? selected : null;
    return [
      if (closing) ...[
        Text(
          'Archive ${selected?.label ?? row.title}?',
          style: Theme.of(context).textTheme.titleLarge,
        ),
        const Text(
          'The record will be retired from active use. The service checks for ongoing activity before archiving.',
        ),
        if (view == _View.archive)
          field('reason', 'Reason for archiving', max: 500),
      ] else ...[
        if (view == _View.add) ...[
          Text('Add to ${selected?.label ?? row.title}'),
          DropdownButtonFormField<String>(
            initialValue: unitType,
            decoration: const InputDecoration(labelText: 'Unit type'),
            items: [
              for (final option in unitTypes)
                DropdownMenuItem(
                  value: option,
                  child: Text(displayWords(option)),
                ),
            ],
            onChanged: (v) {
              if (v != null) {
                setState(() => unitType = v);
              }
            },
          ),
          const SizedBox(height: 12),
        ],
        field(
          'title',
          editing ? 'Property name' : 'Unit name',
          max: editing ? 160 : 80,
          value: editing ? row.title : unit?.label,
        ),
        if (editing)
          field(
            'description',
            'Description',
            value: row.description,
            max: 10000,
          ),
        for (final key in dimensions)
          field(
            key,
            key == 'floor_area_sqm' ? 'Floor area (m²)' : displayWords(key),
            integer: true,
            value: (editing ? row.dimensions[key] : unit?.dimensions[key])
                ?.toString(),
          ),
      ],
      FilledButton(
        onPressed: save,
        child: Text(
          closing
              ? 'Confirm archive'
              : editing
              ? 'Save property changes'
              : 'Save unit',
        ),
      ),
      TextButton(
        onPressed: () {
          if (editing || view == _View.archive) {
            show(_View.info);
          } else {
            show(_View.units);
          }
        },
        child: const Text('Cancel'),
      ),
    ];
  }

  List<Widget> hierarchy() {
    final labels = {
      for (final item in units ?? <OwnerUnit>[]) item.id: item.label,
    };
    return [
      Text(
        'Buildings and units',
        style: Theme.of(context).textTheme.titleLarge,
      ),
      SwitchListTile(
        title: const Text('Include archived'),
        value: archived,
        onChanged: (value) {
          archived = value;
          list();
        },
      ),
      if (editable)
        FilledButton.icon(
          onPressed: () => show(_View.add),
          icon: const Icon(Icons.add),
          label: const Text('Add unit'),
        ),
      if (units == null && !busy)
        OutlinedButton(onPressed: list, child: const Text('Reload units')),
      if (units?.isEmpty == true) const Text('No units in this view.'),
      for (final item in units?.take(shown) ?? <OwnerUnit>[])
        ExpansionTile(
          key: ValueKey(item.id),
          title: Text(item.label),
          subtitle: Text(
            [
              if (item.parent != null) labels[item.parent] ?? item.parent!,
              displayWords(item.type),
              displayWords(item.status),
            ].join(' · '),
          ),
          children: [
            SelectableText(item.id),
            for (final field in item.dimensions.entries)
              ListTile(
                title: Text(displayWords(field.key)),
                trailing: Text(field.value.toString()),
              ),
            if (editable && item.status == 'ACTIVE')
              Wrap(
                children: [
                  TextButton(
                    onPressed: () => show(_View.change, item),
                    child: const Text('Edit unit'),
                  ),
                  TextButton(
                    onPressed: () => show(_View.add, item),
                    child: const Text('Add inside'),
                  ),
                  TextButton(
                    onPressed: () => show(_View.retire, item),
                    child: const Text('Archive unit'),
                  ),
                ],
              ),
          ],
        ),
      if ((units?.length ?? 0) > shown)
        OutlinedButton(
          onPressed: () => setState(() => shown += 20),
          child: const Text('Show more units'),
        ),
    ];
  }

  @override
  Widget build(BuildContext context) => ListView(
    key: ValueKey(view),
    padding: const EdgeInsets.all(20),
    children: [
      TextButton.icon(
        onPressed: busy
            ? null
            : view == _View.info
            ? widget.close
            : () => show(_View.info),
        icon: const Icon(Icons.arrow_back),
        label: Text(view == _View.info ? 'My properties' : 'Property details'),
      ),
      // Status changes must not move stateful editors between sliver slots.
      Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          if (busy) const LinearProgressIndicator(),
          if (cancelTransfer != null)
            TextButton(
              onPressed: cancelTransfer,
              child: const Text('Cancel upload'),
            ),
          if (error != null) Semantics(liveRegion: true, child: Text(error!)),
        ],
      ),
      if (profile case final row?) ...[
        Text(row.title, style: Theme.of(context).textTheme.headlineMedium),
        Text('${displayWords(row.type)} · ${displayWords(row.status)}'),
        const SizedBox(height: 16),
        IgnorePointer(
          ignoring: busy,
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              if (view == _View.info) ...[
                Text(row.address),
                Text(row.timezone),
                if (row.description.isNotEmpty) Text(row.description),
                for (final item in row.dimensions.entries)
                  ListTile(
                    title: Text(displayWords(item.key)),
                    trailing: Text(item.value.toString()),
                  ),
                SelectableText(row.id),
                const SizedBox(height: 16),
                if (editable)
                  FilledButton(
                    onPressed: () => show(_View.edit),
                    child: const Text('Edit property'),
                  ),
                OutlinedButton(
                  onPressed: list,
                  child: const Text('Buildings and units'),
                ),
                OutlinedButton(
                  onPressed: () => show(_View.utilities),
                  child: const Text('Utilities'),
                ),
                OutlinedButton(
                  onPressed: () => show(_View.facilities),
                  child: const Text('Assets and servicing'),
                ),
                OutlinedButton(
                  onPressed: () => show(_View.charges),
                  child: const Text('Service charges'),
                ),
                OutlinedButton(
                  onPressed: () => history(),
                  child: const Text('Property history'),
                ),
                if (editable && widget.session.current?.role == 'OWNER')
                  ExpansionTile(
                    title: const Text(
                      'Use this property for professional services',
                    ),
                    children: [
                      const Text(
                        'Register this property in your personal workspace after ownership review. Ownesto checks your authority before linking the record.',
                      ),
                      OutlinedButton(
                        onPressed: busy ? null : register,
                        child: const Text('Register verified property'),
                      ),
                      if (registered case final place?)
                        SelectableText(
                          '${place.title} · Workspace reference ${place.id}',
                        ),
                    ],
                  ),
                if (editable)
                  TextButton(
                    onPressed: () => show(_View.archive),
                    child: const Text('Archive property'),
                  ),
              ] else if (view == _View.utilities)
                _Utilities(host: this)
              else if (view == _View.facilities)
                _Facilities(host: this)
              else if (view == _View.charges)
                ServiceCharges(
                  property: id,
                  api: api,
                  run: action,
                  editable: editable,
                  picking: widget.picking ?? (_) {},
                  cancel: transferChanged,
                )
              else if (view == _View.history) ...[
                if (events?.rows.isEmpty == true)
                  const Text('No events recorded.'),
                for (final event in events?.rows ?? <PropertyEvent>[])
                  ListTile(
                    leading: const Icon(Icons.history),
                    title: Text(displayWords(event.event)),
                    subtitle: Text('${event.at}\n${event.summary}'),
                  ),
                if (events?.next != null)
                  TextButton(
                    onPressed: () => history(events!.next),
                    child: const Text('Earlier events'),
                  ),
                TextButton(
                  onPressed: () => history(),
                  child: const Text('Most recent'),
                ),
              ] else if (view == _View.units)
                ...hierarchy()
              else
                ...edit(row),
            ],
          ),
        ),
      ] else if (!busy)
        OutlinedButton(onPressed: load, child: const Text('Reload property')),
    ],
  );
}
