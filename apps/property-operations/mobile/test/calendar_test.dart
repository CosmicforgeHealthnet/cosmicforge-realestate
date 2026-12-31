import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  String id(int number) =>
      '0193bc5e-f780-7000-8000-${number.toString().padLeft(12, "0")}';
  Map<String, dynamic> data(String state) => {
    'id': id(1),
    'version': 2,
    'title': 'Boundary visit',
    'kind': 'SITE_VISIT',
    'account_id': id(5),
    'state': state,
    'mode': 'IN_PERSON',
    'starts_at': '2027-01-21T11:00:00Z',
    'ends_at': '2027-01-21T12:00:00Z',
    'mandate_id': id(3),
    'timezone': 'Africa/Lagos',
    'reschedules': 0,
    'directions': '',
    'access_requirements': '',
    'attendee_name': '',
    'attendee_authority': '',
    'reason': '',
  };
  test('an appointment never grants entry implicitly or without scope', () {
    final v = PracticeVisit(data('PROPOSED'));
    expect(v.answer(false, false, '', '')['allows_access'], false);
    expect(() => v.answer(false, true, '', ''), throwsA(Problem.invalid));
    expect(() => v.answer(true, true, 'Garden', ''), throwsA(Problem.invalid));
    expect(v.answer(false, true, 'Garden', '')['scope'], 'Garden');
    final remote = PracticeVisit({
      ...data('PROPOSED'),
      'kind': 'CONSULTATION',
      'mode': 'REMOTE',
    });
    expect(
      () => remote.answer(false, true, 'Garden', ''),
      throwsA(Problem.invalid),
    );
  });
  test('representative is named and final visits cannot be changed', () {
    final current = PracticeVisit({
      ...data('CONFIRMED'),
      'representative_id': id(7),
    });
    expect(current.holder, id(7));
    expect(
      () => current.answer(false, false, '', ''),
      throwsA(Problem.conflict),
    );
    expect(current.answer(true, false, '', 'Cancelled')['version'], 2);
    expect(
      () => PracticeVisit(data('COMPLETED')).answer(true, false, '', ''),
      throwsA(Problem.conflict),
    );
  });
  test('timeline rejects events and mandates outside selected property', () {
    final view = {
      'decisions': 'Refer to the property service',
      'more': false,
      'mandates': [
        {
          'id': id(1),
          'title': 'Review',
          'practice': 'Test',
          'property_ref': id(2),
        },
      ],
      'money': [],
      'steps': [],
    };
    expect(PracticeTimeline(view, property: id(2)).works.length, 1);
    expect(
      () => PracticeTimeline(view, property: id(3)),
      throwsA(Problem.contract),
    );
    expect(
      () => PracticeTimeline({
        ...view,
        'steps': [
          {
            'id': id(7),
            'at': '2027-01-21T11:00:00Z',
            'kind': 'DOCUMENT',
            'state': 'REQUESTED',
            'amount_minor': 0,
            'mandate_id': id(4),
            'title': 'Plans',
            'remote': false,
            'currency': '',
            'action': '',
          },
        ],
      }),
      throwsA(Problem.contract),
    );
  });
}
