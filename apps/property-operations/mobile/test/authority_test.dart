import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  String id(int number) =>
      '0193bc5e-f780-7000-8000-${number.toString().padLeft(12, "0")}';
  final org = id(1), actor = id(2);
  MemberAuthority me({
    int limit = 10000,
    bool deny = false,
    String currency = 'NGN',
  }) => MemberAuthority(id(3), org, {
    'account_id': actor,
    'status': 'ACTIVE',
    'role_name': 'Reviewer',
    'grants': [
      for (final cap in [
        'approvals:read',
        'approvals:decide',
        'approvals:create',
        'finance:approve',
      ])
        {
          'capability': cap,
          'scope_kind': 'COMPANY',
          'scope_id': org,
          'inherit': true,
          'require_mfa': true,
          'deny': deny && cap == 'finance:approve',
          'effective_at': '2024-01-01T00:00:00Z',
          if (cap == 'finance:approve') ...{
            'currency': currency,
            'amount_limit_minor': limit,
          },
        },
    ],
  });
  Map<String, dynamic> record({
    String? requester,
    String? company,
    String state = 'PENDING',
    bool previous = false,
    String expiry = '2035-09-10T00:00:00Z',
  }) => {
    'version': 1,
    'operation_digest': 'a' * 64,
    'context': {
      'reason': 'Annual valuation',
      'operation': {'professional_charge_id': id(8)},
      'amount_minor': 10000,
      'currency': 'NGN',
    },
    'approval': {
      'id': id(5),
      'requester_id': requester ?? id(4),
      'state': state,
      'deadline': expiry,
      'level': 0,
      'scope': {
        'organisation_id': company ?? org,
        'kind': 'COMPANY',
        'id': company ?? org,
      },
      'policy': {
        'organisation_id': org,
        'version': 1,
        'action': 'COMMERCIAL_EXPENSE_APPROVAL',
        'risk': 'HIGH',
        'distinct_across_levels': true,
        'levels': [
          {'capability': 'finance:approve', 'count': 2, 'require_mfa': true},
        ],
      },
      'decisions': [
        if (previous)
          {
            'actor_id': actor,
            'level': 0,
            'reason': 'Previous review',
            'outcome': 'APPROVED',
            'at': '2025-01-01T00:00:00Z',
          },
      ],
    },
  };
  test(
    'approval page advances over inaccessible rows and rejects mixed organisations',
    () {
      final data = {'items': [], 'limit': 20, 'offset': 0, 'next_offset': 20};
      expect(AuthorityPage(data, me(), 'PENDING', 0).next, 20);
      expect(
        () => AuthorityPage(
          {
            ...data,
            'items': [record(company: id(9))],
          },
          me(),
          'PENDING',
          0,
        ),
        throwsA(Problem.contract),
      );
      expect(
        () => AuthorityPage({...data, 'next_offset': 21}, me(), 'PENDING', 0),
        throwsA(Problem.contract),
      );
    },
  );
  test('exact amount, currency, deny and previous reviewer rules', () {
    expect(AuthorityItem(record(), me(), detail: true).choices, [
      AuthorityChoice.approve,
      AuthorityChoice.reject,
    ]);
    for (final member in [
      me(limit: 9999),
      me(currency: 'USD'),
      me(deny: true),
    ]) {
      expect(AuthorityItem(record(), member, detail: true).choices, isEmpty);
    }
    for (final data in [
      record(previous: true),
      record(expiry: '2024-01-01T00:00:00Z'),
      record(state: 'APPROVED'),
    ]) {
      expect(AuthorityItem(data, me(), detail: true).choices, isEmpty);
    }
  });
  test('requester may submit or cancel draft but never approve it', () {
    expect(
      AuthorityItem(
        record(requester: actor, state: 'DRAFT'),
        me(),
        detail: true,
      ).choices,
      [AuthorityChoice.submit, AuthorityChoice.cancel],
    );
    expect(
      AuthorityItem(record(requester: actor), me(), detail: true).choices,
      [AuthorityChoice.cancel],
    );
    expect(AuthorityItem(record(), me()).choices, isEmpty);
  });
}
