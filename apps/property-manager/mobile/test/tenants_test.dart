import 'package:flutter_test/flutter_test.dart';
import 'package:property_manager/main.dart';
import 'package:property_manager/gateway.dart';

void main() {
  test('rate limit uses server time without exposing internal error text', () {
    final now = DateTime.utc(2026, 1, 1);
    expect(retrySeconds('38', now), 38);
    expect(retrySeconds('Thu, 01 Jan 2026 00:01:05 GMT', now), 65);
    expect(retrySeconds('bad header', now), 0);
    expect(retrySeconds('-3', now), 0);
    expect(
      const GatewayError(429, 'THROTTLED', 35).toString(),
      contains('35 seconds'),
    );
  });
  test('checklist, keys and owner decision are separate departure steps', () {
    final departure = <String, dynamic>{'status': 'OPEN', 'version': 2};
    final row = <String, dynamic>{
      'id': 'tenancy',
      'version': 5,
      'move_out': departure,
      'status': 'MOVE_OUT_PENDING',
    };
    expect(departureSteps(row), ['SCHEDULE_INSPECTION']);
    expect(
      () => departureTarget(row, 'COMPLETE'),
      throwsA(isA<GatewayError>()),
    );
    row['checklists'] = [
      {'phase': 'MOVE_OUT', 'status': 'ACKNOWLEDGED'},
    ];
    expect(departureSteps(row), contains('COMPLETE_INSPECTION'));
    departure['status'] = 'INSPECTED';
    expect(departureSteps(row), ['KEYS_RETURNED']);
    departure['keys_returned'] = true;
    expect(departureTarget(row, 'COMPLETE'), {
      'tenancy_id': 'tenancy',
      'version': 5,
      'action': 'COMPLETE',
      'move_out_version': 2,
    });
    row['status'] = 'ENDED';
    expect(departureSteps(row), isEmpty);
  });
  test('notices require platform tenant and respect template policy', () {
    final row = <String, dynamic>{
      'customer_ref_id': 'profile',
      'template_required': ['TERMINATION'],
      'status': 'ACTIVE',
    };
    expect(tenantNoticeChoices(row), isNot(contains('TERMINATION')));
    row['notice_options'] = [
      {'id': 'approved', 'notice_type': 'TERMINATION'},
    ];
    expect(tenantNoticeChoices(row)['approved'], {
      'template_id': 'approved',
      'notice_type': 'TERMINATION',
    });
    row.remove('customer_ref_id');
    expect(tenantNoticeChoices(row), isEmpty);
  });
}
