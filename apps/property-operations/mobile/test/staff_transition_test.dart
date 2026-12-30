import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  String id(int number) =>
      '0193bc5e-f780-7000-8000-${number.toString().padLeft(12, "0")}';
  MemberAuthority member({bool denied = false, int staff = 6}) =>
      MemberAuthority(id(1), id(2), {
        'account_id': id(3),
        'staff_id': id(staff),
        'status': 'ACTIVE',
        'role_name': 'Director',
        'grants': [
          for (final grant in [
            'staff:read',
            'staff:write',
            if (denied) 'denied',
          ])
            {
              'capability': grant == 'denied' ? 'staff:write' : grant,
              'scope_id': id(2),
              'scope_kind': 'COMPANY',
              'effective_at': '2025-01-01T10:00:00Z',
              'inherit': true,
              'deny': grant == 'denied',
              'require_mfa': true,
            },
        ],
      });
  final row = {
    'staff_id': id(4),
    'display_name': 'Employee',
    'email': 'test@example.test',
    'account_id': id(8),
    'role_name': 'Operations',
    'role_version': 2,
    'scope_kind': 'COMPANY',
    'scope_id': id(2),
    'version': 2,
    'status': 'HANDOVER_PENDING',
    'kind': 'STAFF',
    'effective_at': '2026-03-01T10:00:00Z',
    'grants': [],
  };
  final move = {
    'handover_id': id(5),
    'status': 'PENDING',
    'successor_membership_id': id(6),
    'staff_id': id(4),
    'version': 1,
    'reason': 'New duties',
    'created_at': '2026-03-01T10:00:00Z',
  };
  test(
    'only designated staff can acknowledge, completion is a separate action',
    () {
      final current = StaffTransition(MembershipRow(row, member()), move);
      expect(current.choices, contains(StaffChange.acknowledge));
      expect(current.choices, isNot(contains(StaffChange.complete)));
      expect(
        StaffTransition(MembershipRow(row, member(staff: 7)), move).choices,
        isNot(contains(StaffChange.acknowledge)),
      );
      final done = StaffTransition(MembershipRow(row, member()), {
        ...move,
        'status': 'COMPLETED',
      });
      expect(done.choices, contains(StaffChange.terminate));
      expect(current.choices, isNot(contains(StaffChange.terminate)));
    },
  );
  test('no self administration, denied scope or stale decisions', () {
    expect(
      MembershipRow({...row, 'account_id': id(3)}, member()).editable,
      isFalse,
    );
    expect(MembershipRow(row, member(denied: true)).editable, isFalse);
    expect(
      () => MembershipRow({...row, 'scope_id': id(7)}, member()),
      throwsA(Problem.contract),
    );
    final current = StaffTransition(MembershipRow(row, member()), move);
    final stale = StaffTransition(MembershipRow(row, member()), {
      ...move,
      'version': 2,
    });
    expect(
      () => current.revalidate(stale, StaffChange.acknowledge),
      throwsA(Problem.conflict),
    );
  });
}
