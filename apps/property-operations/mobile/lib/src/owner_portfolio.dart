import 'package:flutter/material.dart';

import 'gateway.dart';
import 'property_register.dart';
import 'models.dart';
import 'portfolio_home.dart';
import 'session_controller.dart';

class OwnerPortfolio extends StatefulWidget {
  const OwnerPortfolio({
    super.key,
    this.picking,
    this.onReview,
    this.guide,
    this.status,
    required this.session,
    required this.gateway,
  });

  final ValueChanged<bool>? picking;
  final ValueChanged<OwnerRecord>? onReview;
  final WorkspaceGuide? guide;
  final String? status;
  final SessionController session;
  final Gateway gateway;

  @override
  State<OwnerPortfolio> createState() => _OwnerPortfolioState();
}

class _OwnerPortfolioState extends State<OwnerPortfolio> {
  late Future<({List<OwnerRecord> items, String? cursor})?> _page;
  String? _cursor;
  final _previous = <String?>[];
  OwnerRecord? _created;
  String? _details;
  late String? status = widget.status;
  late bool guiding = widget.guide?.step == 'draft';

  void finishGuide(String value) {
    setState(() => guiding = false);
    widget.guide?.save(value);
  }

  @override
  void initState() {
    super.initState();
    _page = _load();
  }

  Future<({List<OwnerRecord> items, String? cursor})?> _load() async {
    await Future<void>.delayed(Duration.zero);
    if (!mounted) return null;
    await widget.session.waitUntilIdle();
    if (!mounted) return null;
    return widget.session.workspaceRequest(
      (scope) => widget.gateway.ownerProperties(
        scope,
        cursor: _cursor,
        status: status,
      ),
    );
  }

  void _selectPage(String? cursor) {
    setState(() {
      _cursor = cursor;
      _page = _load();
    });
  }

  Future<void> _addProperty() async {
    final workspace = widget.session.current;
    if (workspace == null) return;
    final result = await showModalBottomSheet<OwnerRecord>(
      context: context,
      useSafeArea: true,
      isScrollControlled: true,
      builder: (context) => _NewProperty(
        guiding: guiding,
        session: widget.session,
        gateway: widget.gateway,
        workspace: workspace,
      ),
    );
    if (!mounted ||
        result == null ||
        widget.session.current?.id != workspace.id) {
      return;
    }
    if (guiding) finishGuide('complete');
    setState(() {
      status = null;
      _created = result;
      _cursor = null;
      _previous.clear();
      _page = _load();
    });
  }

  @override
  Widget build(BuildContext context) => _details != null
      ? PropertyRegisterPanel(
          id: _details!,
          picking: widget.picking,
          session: widget.session,
          api: widget.gateway,
          close: () {
            setState(() {
              _details = null;
              _created = null;
              _page = _load();
            });
          },
        )
      : FutureBuilder(
          future: _page,
          builder: (context, snapshot) => ListView(
            padding: const EdgeInsets.all(24),
            children: [
              Text(
                'My properties',
                style: Theme.of(context).textTheme.headlineMedium,
              ),
              const SizedBox(height: 8),
              Text(widget.session.current?.title ?? 'Personal workspace'),
              const SizedBox(height: 16),
              if (guiding)
                GuidePanel(
                  title: '3 · Add a property',
                  text:
                      'Choose Add property. Enter the address exactly as it appears on the supporting documents. You can leave before saving.',
                  controls: [
                    TextButton(
                      onPressed: () {
                        finishGuide('portfolio');
                        widget.session.open(Area.dashboard);
                      },
                      child: const Text('Back'),
                    ),
                    TextButton(
                      onPressed: () => finishGuide('paused:draft'),
                      child: const Text('Pause'),
                    ),
                    TextButton(
                      onPressed: () => finishGuide('skipped'),
                      child: const Text('Skip'),
                    ),
                  ],
                ),
              if (status != null)
                Align(
                  alignment: Alignment.centerLeft,
                  child: InputChip(
                    label: Text(_words(status!)),
                    onDeleted: widget.session.busy
                        ? null
                        : () {
                            status = null;
                            _previous.clear();
                            _selectPage(null);
                          },
                  ),
                ),
              FilledButton.icon(
                style: guiding
                    ? FilledButton.styleFrom(
                        side: BorderSide(
                          color: Theme.of(context).colorScheme.secondary,
                          width: 4,
                        ),
                      )
                    : null,
                onPressed: widget.session.busy ? null : _addProperty,
                icon: const Icon(Icons.add),
                label: const Text('Add property'),
              ),
              if (_created case final record?)
                Padding(
                  padding: const EdgeInsets.symmetric(vertical: 12),
                  child: Semantics(
                    liveRegion: true,
                    child: Text('Draft saved for ${record.title}.'),
                  ),
                ),
              if (_created != null && widget.onReview != null)
                OutlinedButton.icon(
                  onPressed: widget.session.busy
                      ? null
                      : () => widget.onReview!(_created!),
                  icon: const Icon(Icons.verified_user_outlined),
                  label: const Text('Review ownership evidence'),
                ),
              if (snapshot.connectionState == ConnectionState.waiting)
                const Text('Loading properties…'),
              if (snapshot.data?.items.isEmpty == true)
                const Text('There are no properties on this page.'),
              if (snapshot.connectionState == ConnectionState.done &&
                  snapshot.data == null)
                OutlinedButton(
                  onPressed: () => _selectPage(_cursor),
                  child: const Text('Reload properties'),
                ),
              for (final record
                  in snapshot.data?.items ?? const <OwnerRecord>[])
                Card(
                  child: ExpansionTile(
                    title: Text(record.title),
                    subtitle: Text(
                      '${_words(record.status)} · ${_words(record.type)}',
                    ),
                    children: [
                      ListTile(
                        title: const Text('Property ID'),
                        subtitle: SelectableText(record.id),
                      ),
                      ListTile(
                        leading: const Icon(Icons.home_work_outlined),
                        title: const Text("Property details"),
                        subtitle: const Text(
                          "Edit, manage units and view history",
                        ),
                        onTap: () => setState(() => _details = record.id),
                      ),
                      if (widget.onReview != null)
                        ListTile(
                          leading: const Icon(Icons.verified_user_outlined),
                          title: const Text('Ownership evidence'),
                          trailing: const Icon(Icons.chevron_right),
                          onTap: () => widget.onReview!(record),
                        ),
                      ListTile(
                        title: const Text('Category'),
                        subtitle: Text(_words(record.category)),
                      ),
                    ],
                  ),
                ),
              if (_previous.isNotEmpty || snapshot.data?.cursor != null)
                Wrap(
                  spacing: 12,
                  children: [
                    OutlinedButton(
                      onPressed: _previous.isEmpty || widget.session.busy
                          ? null
                          : () => _selectPage(_previous.removeLast()),
                      child: const Text('Previous'),
                    ),
                    OutlinedButton(
                      onPressed:
                          snapshot.data?.cursor == null || widget.session.busy
                          ? null
                          : () {
                              final next = snapshot.data!.cursor;
                              if (next != _cursor &&
                                  !_previous.contains(next)) {
                                _previous.add(_cursor);
                                _selectPage(next);
                              }
                            },
                      child: const Text('Next'),
                    ),
                  ],
                ),
            ],
          ),
        );
}

String _words(String value) => value.isEmpty
    ? value
    : value[0] + value.substring(1).toLowerCase().replaceAll('_', ' ');

class _NewProperty extends StatefulWidget {
  const _NewProperty({
    required this.session,
    required this.gateway,
    required this.workspace,
    required this.guiding,
  });

  final SessionController session;
  final Gateway gateway;
  final Workspace workspace;
  final bool guiding;

  @override
  State<_NewProperty> createState() => _NewPropertyState();
}

class _NewPropertyState extends State<_NewProperty> {
  final _form = GlobalKey<FormState>();
  final _title = TextEditingController(),
      _type = TextEditingController(),
      _street = TextEditingController(),
      _city = TextEditingController(),
      _region = TextEditingController(),
      _country = TextEditingController(text: 'NG');
  String _category = 'RESIDENTIAL';
  String? _previousForm, _intent;
  bool _sending = false;
  static const _categories = ['RESIDENTIAL', 'COMMERCIAL', 'LAND', 'MIXED_USE'];

  @override
  void dispose() {
    for (final controller in [
      _title,
      _type,
      _street,
      _city,
      _region,
      _country,
    ]) {
      controller.dispose();
    }
    super.dispose();
  }

  Future<void> _save() async {
    if (_sending || !_form.currentState!.validate()) return;
    if (widget.session.current?.id != widget.workspace.id) {
      Navigator.of(context).pop();
      return;
    }
    setState(() => _sending = true);
    final data = {
      'title': _title.text.trim(),
      'category': _category,
      'property_type': _type.text.trim().toUpperCase(),
      'address': {
        'line1': _street.text.trim(),
        'city': _city.text.trim(),
        'state_region': _region.text.trim(),
        'country_code': _country.text.trim().toUpperCase(),
      },
    };
    if (_previousForm != data.toString()) {
      _previousForm = data.toString();
      _intent = widget.gateway.newIntent();
    }
    final result = await widget.session.workspaceRequest(
      (scope) => widget.gateway.createOwnerProperty(scope, data, _intent!),
    );
    if (!mounted) return;
    if (result != null) {
      Navigator.of(context).pop(result);
    } else {
      setState(() => _sending = false);
    }
  }

  Widget _field(
    String label,
    TextEditingController controller,
    int maximum, {
    RegExp? pattern,
    int minimum = 1,
  }) => TextFormField(
    controller: controller,
    enabled: !_sending,
    maxLength: maximum,
    decoration: InputDecoration(labelText: label, counterText: ''),
    validator: (value) {
      final clean = (value ?? '').trim();
      if (clean.length < minimum ||
          (pattern != null && !pattern.hasMatch(clean))) {
        return 'Check the value for $label.';
      }
      return null;
    },
  );

  @override
  Widget build(BuildContext context) {
    final inset = MediaQuery.viewInsetsOf(context).bottom;
    final pattern = RegExp(r'^[A-Za-z][A-Za-z0-9_]{1,39}$');
    return SafeArea(
      top: false,
      child: SingleChildScrollView(
        padding: EdgeInsets.fromLTRB(24, 24, 24, inset + 24),
        child: Form(
          key: _form,
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              Text(
                'New property draft',
                style: Theme.of(context).textTheme.headlineMedium,
              ),
              Text(widget.workspace.title),
              if (widget.guiding)
                const Text(
                  '4 · Save your draft to finish this walkthrough. Uploading evidence and submitting your claim are separate steps.',
                ),
              if (widget.session.problem case final problem?)
                Semantics(liveRegion: true, child: Text(problem.message)),
              for (final field in [
                _field('Property name', _title, 160, minimum: 3),
                DropdownButtonFormField<String>(
                  initialValue: _category,
                  decoration: const InputDecoration(labelText: 'Category'),
                  items: _categories
                      .map(
                        (category) => DropdownMenuItem(
                          value: category,
                          child: Text(_words(category)),
                        ),
                      )
                      .toList(),
                  onChanged: _sending
                      ? null
                      : (value) {
                          if (value != null) setState(() => _category = value);
                        },
                ),
                _field('Property type', _type, 40, pattern: pattern),
                _field('Street address', _street, 200),
                _field('City or town', _city, 100),
                _field('State or region', _region, 100),
                _field(
                  'Country code',
                  _country,
                  2,
                  pattern: RegExp(r'^[A-Za-z]{2}$'),
                ),
              ])
                Padding(padding: const EdgeInsets.only(top: 12), child: field),
              const SizedBox(height: 20),
              FilledButton(
                onPressed: _sending ? null : _save,
                child: Text(_sending ? 'Saving…' : 'Save property draft'),
              ),
            ],
          ),
        ),
      ),
    );
  }
}
