part of 'main.dart';

const applicationReasons = [
  'INCOME_BELOW_POLICY',
  'INCOMPLETE_APPLICATION',
  'REFERENCES_UNSATISFACTORY',
  'OCCUPANCY_LIMIT',
  'MOVE_IN_DATE_MISMATCH',
  'PROPERTY_NO_LONGER_AVAILABLE',
  'OTHER_LAWFUL_REASON',
];

Map<String, String> applicationCriteria(Json row) {
  final policy = row['screening_policy'];
  if (policy is! Json || policy['criteria'] is! List) {
    return {};
  }
  final result = <String, String>{};
  for (final rule in (policy['criteria'] as List).whereType<Json>()) {
    final key = rule['type'], n = rule['int_value'], flag = rule['bool_value'];
    if (key is! String || key.isEmpty) {
      continue;
    }
    if (n is int) {
      result[key] = key == 'MIN_INCOME_MULTIPLE'
          ? '${n / 10000} × monthly rent'
          : n.toString();
    }
    if (flag is bool) {
      result[key] = flag ? 'Yes' : 'No';
    }
  }
  return result;
}

List<String> applicationDecisions(Json row, bool owner) {
  if (!owner) {
    return switch (row['state']) {
      'SCREENING' => ['APPROVE', 'REJECT'],
      'SUBMITTED' => ['REJECT'],
      _ => [],
    };
  }
  final allowed = row['allowed_next_statuses'];
  return [
    if (allowed is List)
      for (final choice in [
        'APPROVED',
        'WAITLISTED',
        'CONDITIONAL',
        'DECLINED',
      ])
        if (allowed.contains(choice)) choice,
  ];
}

Json applicantTarget(Json row, bool owner) => {
  'application_id': row['id'],
  'version': ?row['version'],
  if (owner && row['screening_results'] is List)
    'screening_count': (row['screening_results'] as List).length,
};
Json applicationDecision(Json row, bool owner, String choice, Json values) {
  final condition = (values['condition'] as String?)?.trim() ?? '';
  final note = (values['explanation'] as String?)?.trim() ?? '';
  if (!applicationDecisions(row, owner).contains(choice) ||
      row['id'] is! String ||
      choice == 'CONDITIONAL' && condition.length < 3 ||
      choice == 'DECLINED' &&
          (!applicationReasons.contains(values['reason']) ||
              note.length < 10)) {
    throw const GatewayError(422, 'MISSING_FIELDS');
  }
  return {
    ...applicantTarget(row, owner),
    'decision': choice,
    if (choice == 'CONDITIONAL') 'conditions': [condition],
    if (choice == 'DECLINED') ...{
      'reason_codes': [values['reason']],
      'note': note,
    },
  };
}

class ScreeningHistory extends StatelessWidget {
  const ScreeningHistory(this.row, {super.key});
  final Json row;
  @override
  Widget build(BuildContext context) {
    final criteria = applicationCriteria(row);
    final history = row['screening_results'];
    return Column(
      children: [
        if (row['term_months'] is int)
          _fact('Requested term', "${row['term_months']} months"),
        if (row['occupants'] is int)
          _fact('Occupants', row['occupants'].toString()),
        if (row['has_pets'] is bool)
          _fact('Pets', row['has_pets'] ? 'Yes' : 'No'),
        if (criteria.isNotEmpty) ...[
          Text(
            "Screening policy · Version ${row['screening_policy']['version_no']}",
          ),
          for (final rule in criteria.entries)
            _fact(title(rule.key), rule.value),
        ],
        if (history is List && history.isNotEmpty) ...[
          const Text('Review history'),
          for (final item in history.whereType<Json>())
            if (item['criterion'] is String &&
                item['outcome'] is String &&
                item['source'] is String)
              _fact(
                title(item['criterion']),
                "${title(item['outcome'])} · ${title(item['source'])}",
              ),
        ],
      ],
    );
  }
}
