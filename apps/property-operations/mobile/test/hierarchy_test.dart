import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  String id(int number) =>
      '0193bc5e-f780-7000-8000-${number.toString().padLeft(12, "0")}';
  MemberAuthority member({bool denied = false}) =>
      MemberAuthority(id(1), id(2), {
        'account_id': id(3),
        'status': 'ACTIVE',
        'role_name': 'Director',
        'grants': [
          for (final grant in [
            'hierarchy:read',
            'hierarchy:write',
            if (denied) 'denied',
          ])
            {
              'capability': grant == 'denied' ? 'hierarchy:write' : grant,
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
    'id': id(4),
    'name': 'West',
    'organisation_id': id(2),
    'version': 2,
    'status': 'ACTIVE',
  };
  test('company scope rejects foreign records and denies take priority', () {
    expect(CompanyUnit(CompanyLevel.regions, member(), row).editable, isTrue);
    expect(
      CompanyUnit(CompanyLevel.regions, member(denied: true), row).editable,
      isFalse,
    );
    expect(
      () => CompanyUnit(CompanyLevel.regions, member(), {
        ...row,
        'organisation_id': id(5),
      }),
      throwsA(Problem.contract),
    );
    expect(
      () => CompanyUnit(CompanyLevel.teams, member(), row),
      throwsA(Problem.contract),
    );
  });
  test('filtered records cannot determine whether a later page exists', () {
    final data = {'items': [], 'limit': 20, 'offset': 0, 'next_offset': 20};
    expect(
      CompanyUnits(CompanyLevel.branches, member(), data, 0, null).next,
      20,
    );
    expect(
      () => CompanyUnits(
        CompanyLevel.branches,
        member(),
        {...data, 'next_offset': 21},
        0,
        null,
      ),
      throwsA(Problem.contract),
    );
    expect(
      CompanyUnits(
        CompanyLevel.branches,
        member(),
        {...data, 'next_offset': 0},
        0,
        null,
      ).next,
      isNull,
    );
  });
}
