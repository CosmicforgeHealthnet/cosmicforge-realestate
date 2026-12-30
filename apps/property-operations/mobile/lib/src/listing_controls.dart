part of 'owner_operations.dart';

class _Choice extends StatelessWidget {
  const _Choice({
    required this.label,
    required this.choices,
    required this.value,
    required this.onChanged,
  });
  final String label, value;
  final List<String> choices;
  final ValueChanged<String> onChanged;
  @override
  Widget build(BuildContext context) => Padding(
    padding: const EdgeInsets.only(bottom: 16),
    child: DropdownButtonFormField<String>(
      key: ValueKey('$label/$value'),
      initialValue: value,
      isExpanded: true,
      decoration: InputDecoration(labelText: label),
      items: [
        for (final option in choices)
          DropdownMenuItem(value: option, child: Text(displayWords(option))),
      ],
      onChanged: (v) {
        if (v != null) onChanged(v);
      },
    ),
  );
}

class _CopyFields extends StatelessWidget {
  const _CopyFields(
    this.title,
    this.description, {
    this.listing = true,
    this.onChange,
  });
  final TextEditingController title, description;
  final bool listing;
  final VoidCallback? onChange;
  @override
  Widget build(BuildContext context) => Column(
    children: [
      TextField(
        controller: title,
        maxLength: listing ? 160 : 120,
        decoration: const InputDecoration(labelText: 'Title'),
        onChanged: (_) => onChange?.call(),
      ),
      TextField(
        controller: description,
        maxLength: listing ? 10000 : 4000,
        minLines: 3,
        maxLines: 8,
        decoration: const InputDecoration(labelText: 'Description'),
        onChanged: (_) => onChange?.call(),
      ),
    ],
  );
}

int? parseListingAmount(String text) {
  if (!RegExp(r'^[0-9]{1,13}(\.[0-9]{1,2})?$').hasMatch(text)) return null;
  final parts = text.split('.');
  final minor =
      int.parse(parts.first) * 100 +
      (parts.length == 1 ? 0 : int.parse(parts.last.padRight(2, '0')));
  return minor > 0 && minor <= 100000000000000 ? minor : null;
}

class _ListingControls extends StatefulWidget {
  const _ListingControls({
    super.key,
    required this.record,
    required this.picking,
    required this.cancel,
    required this.run,
    required this.api,
    required this.updated,
    required this.refresh,
  });
  final OwnerListing record;
  final ValueChanged<bool> picking;
  final ValueChanged<VoidCallback?> cancel;
  final Gateway api;
  final Future<T?> Function<T>(Future<T> Function(Session)) run;
  final ValueChanged<OwnerListing> updated;
  final VoidCallback refresh;
  @override
  State<_ListingControls> createState() => _ListingState();
}

class _ListingState extends State<_ListingControls> {
  bool photos = false, slots = false;
  OwnerListing get row => widget.record;
  late final title = TextEditingController(text: row.title),
      description = TextEditingController(text: row.description);
  final amount = TextEditingController();
  late String period = switch (row.type) {
    'SALE' => 'TOTAL',
    'SHORT_LET' => 'NIGHT',
    _ => 'MONTH',
  };
  late String cycle = switch (row.type) {
    'SALE' => 'ONE_TIME',
    'SHORT_LET' => 'PER_STAY',
    _ => 'MONTHLY',
  };
  String? warning;
  ListingAction? confirm;
  ListingPrice? price;
  ListingPreview? preview;
  final keys = <ListingAction, String>{};
  @override
  void dispose() {
    for (final c in [title, description, amount]) {
      c.dispose();
    }
    super.dispose();
  }

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) loadPrice();
    });
  }

  final edits = <String, String>{};
  Widget term(String field) {
    final current = row.details[field];
    final label = displayWords(field);
    final options = switch (field) {
      'furnishing' => _furnishing,
      'fit_out' => _fit,
      _ => _switches.contains(field) ? ['YES', 'NO'] : null,
    };
    void edit(String input) {
      edits[field] = input;
      changed();
    }

    if (options != null) {
      final value =
          edits[field] ??
          (current == true
              ? 'YES'
              : current == false
              ? 'NO'
              : current?.toString() ?? '');
      return _Choice(
        label: label,
        choices: ['UNSPECIFIED', ...options],
        value: options.contains(value) ? value : 'UNSPECIFIED',
        onChanged: (v) => edit(v == 'UNSPECIFIED' ? '' : v),
      );
    }
    final time = field.endsWith('_time');
    return Padding(
      padding: const EdgeInsets.only(bottom: 14),
      child: TextFormField(
        key: ValueKey(field),
        initialValue: current?.toString(),
        keyboardType: time
            ? TextInputType.datetime
            : _termLimits.containsKey(field)
            ? TextInputType.number
            : TextInputType.text,
        maxLines: field == 'house_rules' ? 4 : 1,
        maxLength: switch (field) {
          'house_rules' => 4000,
          'permitted_use' => 200,
          'title_document_type' => 40,
          _ => null,
        },
        decoration: InputDecoration(
          labelText: label,
          hintText: time ? '14:30' : null,
        ),
        onChanged: edit,
      ),
    );
  }

  bool get dirty =>
      edits.isNotEmpty ||
      title.text != row.title ||
      description.text != row.description ||
      amount.text.isNotEmpty;
  void changed() {
    setState(() {
      preview = null;
      confirm = null;
      warning = null;
    });
  }

  Future<void> save() async {
    if (title.text.trim().length < 5) {
      setState(() => warning = 'Enter at least five characters for the title.');
      return;
    }
    Map<String, dynamic> terms;
    try {
      terms = applyListingTerms(row, edits);
    } on FormatException catch (e) {
      setState(() => warning = e.message);
      return;
    }
    final result = await widget.run(
      (s) => widget.api.reviseListing(
        s,
        row,
        title: title.text.trim(),
        description: description.text.trim(),
        details: terms,
      ),
    );
    if (mounted && result != null) widget.updated(result);
  }

  Future<void> loadPrice() async {
    final result = await widget.run((s) => widget.api.price(s, row));
    if (mounted && result != null) setState(() => price = result);
  }

  Future<void> savePrice() async {
    final minor = parseListingAmount(amount.text.trim());
    if (minor == null) {
      setState(
        () => warning =
            'Enter a positive NGN amount with no more than two decimal places.',
      );
      return;
    }
    final result = await widget.run(
      (s) => widget.api.price(
        s,
        row,
        version: price!.version,
        change: {
          'currency': 'NGN',
          'base_amount_minor': minor,
          'base_period': period,
          'payment_cycle': cycle,
        },
      ),
    );
    if (!mounted || result == null) return;
    amount.clear();
    setState(() {
      price = result;
      warning = null;
      preview = null;
      confirm = null;
    });
    widget.refresh();
  }

  Future<void> check() async {
    changed();
    final result = await widget.run((s) => widget.api.preview(s, row));
    if (mounted && result != null) setState(() => preview = result);
  }

  Future<void> transition(ListingAction action) async {
    if (dirty ||
        confirm != action ||
        action == ListingAction.publish && preview?.canPublish != true) {
      return;
    }
    final result = await widget.run(
      (s) => widget.api.reviseListing(
        s,
        row,
        action: action,
        key: keys.putIfAbsent(action, widget.api.newIntent),
      ),
    );
    if (mounted && result != null) widget.updated(result);
  }

  bool market = false;
  @override
  Widget build(BuildContext context) => slots
      ? _ViewingSlots(
          controls: widget,
          close: () => setState(() => slots = false),
        )
      : market
      ? _ListingMarket(
          controls: widget,
          close: () => setState(() => market = false),
        )
      : photos
      ? _PhotoEditor(
          controls: widget,
          close: () => setState(() => photos = false),
        )
      : Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Text(displayWords(row.type)),
            const SizedBox(height: 12),
            _CopyFields(title, description, onChange: changed),
            ExpansionTile(
              maintainState: true,
              title: Text('${displayWords(row.type)} details'),
              children: [
                for (final field in listingFields(row.type)) term(field),
              ],
            ),
            OutlinedButton(onPressed: save, child: const Text('Save details')),
            const Divider(height: 32),
            OutlinedButton.icon(
              onPressed: dirty
                  ? null
                  : () {
                      changed();
                      setState(() => photos = true);
                    },
              icon: const Icon(Icons.collections_outlined),
              label: Text('Manage media · ${row.media.length}'),
            ),
            const SizedBox(height: 10),
            OutlinedButton.icon(
              onPressed: dirty
                  ? null
                  : () {
                      changed();
                      setState(() => market = true);
                    },
              icon: const Icon(Icons.calendar_month_outlined),
              label: const Text('Availability, cost and history'),
            ),
            if (['PUBLISHED', 'PAUSED'].contains(row.status)) ...[
              const SizedBox(height: 10),
              OutlinedButton.icon(
                onPressed: dirty ? null : () => setState(() => slots = true),
                icon: const Icon(Icons.event_available_outlined),
                label: const Text('Viewing slots'),
              ),
            ],
            const SizedBox(height: 24),
            if (row.type == 'SHORT_LET')
              _HostControls(
                key: ValueKey(row.id),
                api: widget.api,
                run: widget.run,
                listing: row,
                currency: price?.currency,
              ),
            Text('Pricing', style: Theme.of(context).textTheme.titleLarge),
            const SizedBox(height: 14),
            if (price case final schedule?) ...[
              if (schedule.amount case final minor?)
                Text(
                  '${formatAmount(schedule.currency!, minor)} per ${schedule.period!.toLowerCase()} · ${displayWords(schedule.cycle!)}',
                )
              else ...[
                TextField(
                  controller: amount,
                  keyboardType: const TextInputType.numberWithOptions(
                    decimal: true,
                  ),
                  decoration: const InputDecoration(
                    labelText: 'Base price in NGN',
                  ),
                  onChanged: (_) => changed(),
                ),
                const SizedBox(height: 12),
                _Choice(
                  label: 'Rate period',
                  choices: pricePeriods,
                  value: period,
                  onChanged: (v) {
                    period = v;
                    changed();
                  },
                ),
                _Choice(
                  label: 'Payment cycle',
                  choices: paymentCycles,
                  value: cycle,
                  onChanged: (v) {
                    cycle = v;
                    changed();
                  },
                ),
                OutlinedButton(
                  onPressed: savePrice,
                  child: const Text('Save base price'),
                ),
              ],
            ] else
              OutlinedButton(
                onPressed: loadPrice,
                child: const Text('Reload pricing'),
              ),
            if (warning != null)
              Semantics(liveRegion: true, child: Text(warning!)),
            const Divider(height: 32),
            if (dirty)
              const Text(
                'Save your changes before previewing or changing the listing status.',
              ),
            FilledButton(
              onPressed: dirty ? null : check,
              child: const Text('Preview listing'),
            ),
            if (preview case final result?)
              Card(
                child: Padding(
                  padding: const EdgeInsets.all(16),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        result.title,
                        style: Theme.of(context).textTheme.titleMedium,
                      ),
                      Text(result.description),
                      for (final problem in result.problems) Text('• $problem'),
                      if (!result.canPublish && result.problems.isEmpty)
                        const Text(
                          'This listing is not eligible for publication.',
                        ),
                    ],
                  ),
                ),
              ),
            if (confirm case final action?) ...[
              Text(
                '${displayWords(action.name)} “${row.title}”?',
                style: Theme.of(context).textTheme.titleMedium,
              ),
              Text('Property · ${row.propertyId}'),
              FilledButton(
                onPressed: () => transition(action),
                child: Text('Confirm ${action.name}'),
              ),
              TextButton(
                onPressed: () => setState(() => confirm = null),
                child: const Text('Cancel'),
              ),
            ] else if (!dirty)
              for (final action in row.actions)
                if (action != ListingAction.publish ||
                    preview?.canPublish == true)
                  OutlinedButton(
                    onPressed: () => setState(() => confirm = action),
                    child: Text(displayWords(action.name)),
                  ),
          ],
        );
}

const _termLimits = {
  'max_guests': 100,
  'min_nights': 365,
  'parking_spaces': 1000,
  'min_term_months': 600,
  'max_occupants': 200,
};
const _switches = {'smoking_allowed', 'pets_allowed', 'instant_book', 'fenced'};
const _furnishing = ['UNFURNISHED', 'SEMI_FURNISHED', 'FURNISHED'];
const _fit = ['SHELL', 'SEMI_FINISHED', 'FINISHED'];

List<String> listingFields(String type) => [
  if (type == 'RENT_LONG_TERM') ...['furnishing', 'max_occupants'],
  if ({'RENT_LONG_TERM', 'COMMERCIAL_LEASE', 'LAND_LEASE'}.contains(type))
    'min_term_months',
  if (type == 'SHORT_LET') ...[
    'max_guests',
    'min_nights',
    'check_in_time',
    'check_out_time',
    'instant_book',
    'house_rules',
  ],
  if (type == 'SALE') 'title_document_type',
  if (type == 'COMMERCIAL_LEASE' || type == 'LAND_LEASE') 'permitted_use',
  if (type == 'LAND_LEASE') 'fenced',
  if (type == 'COMMERCIAL_LEASE') 'fit_out',
  'parking_spaces',
  if (type == 'SHORT_LET' || type == 'RENT_LONG_TERM') ...[
    'smoking_allowed',
    'pets_allowed',
  ],
];

Map<String, dynamic> applyListingTerms(
  OwnerListing listing,
  Map<String, String> edits,
) {
  final data = {...listing.details};
  for (final field in listingFields(listing.type)) {
    if (!edits.containsKey(field)) {
      continue;
    }
    final value = edits[field]!.trim();
    if (value.isEmpty) {
      data.remove(field);
      continue;
    }
    if (_termLimits[field] case final max?) {
      final number = int.tryParse(value);
      final min = field == 'parking_spaces' ? 0 : 1;
      if (number == null || number < min || number > max) {
        throw FormatException(
          '${displayWords(field)} must be between $min and $max.',
        );
      }
      data[field] = number;
    } else if (_switches.contains(field)) {
      if (value != 'YES' && value != 'NO') {
        throw const FormatException('Choose yes or no.');
      }
      data[field] = value == 'YES';
    } else if (field.endsWith('_time') &&
        !RegExp(r'^([01][0-9]|2[0-3]):[0-5][0-9]$').hasMatch(value)) {
      throw const FormatException('Use a 24-hour time such as 14:30.');
    } else if (field == 'title_document_type' &&
        !RegExp(r'^[A-Z][A-Z0-9_]{1,39}$').hasMatch(value)) {
      throw const FormatException(
        'Use the title document code, such as CERTIFICATE_OF_OCCUPANCY.',
      );
    } else {
      data[field] = value;
    }
  }
  return data;
}
