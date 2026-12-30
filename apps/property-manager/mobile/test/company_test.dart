import 'package:flutter_test/flutter_test.dart';
import 'package:property_manager/main.dart';
import 'package:property_manager/generated.dart';

void main() {
  test(
    'invitation credentials are extracted only from a complete secure link',
    () {
      const id = '00000000-0000-7000-8000-000000000022';
      final sample = 'example_' + 'x' * 23;
      final url =
          'https://manager.example/manager/join?invitation_id=$id&token=$sample';
      expect(staffLink(url)?.token, sample);
      expect(staffLink(url)?.id, id);
      expect(staffLink(url.replaceFirst('https:', 'http:')), isNull);
      expect(staffLink(url.replaceFirst(id, 'short')), isNull);
      expect(staffLink(url.split('&').first), isNull);
    },
  );
  test(
    'membership validity and role are checked again on workspace entry',
    () async {
      var allowed = true;
      var roleReads = 0;
      final client = ManagerClient((ref, {path, query, body, key}) async {
        if (ref == 'P144') {
          return {
            'items': [
              {
                'state': 'ACTIVE',
                'firm_id': 'company',
                'role_id': 'inspector',
                'effective_from': '2020-01-01T00:00:00Z',
                'effective_to': allowed ? null : '2020-02-01T00:00:00Z',
              },
            ],
          };
        }
        expect(ref, 'P098');
        expect(path?['firm_id'], 'company');
        roleReads++;
        return {
          'items': [
            {
              'id': 'inspector',
              'capabilities': ['inspection.perform'],
            },
          ],
        };
      });
      final scope = await readScope(client, 'company');
      expect(scope!.can('inspection.perform'), true);
      expect(scope.can('finance.view'), false);
      expect(await readScope(client, 'other'), isNull);
      allowed = false;
      expect(await readScope(client, 'company'), isNull);
      expect(roleReads, 1);
    },
  );
}
