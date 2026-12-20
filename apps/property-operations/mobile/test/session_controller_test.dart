import 'dart:async';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:cosmicforge_property_operations/src/session_controller.dart';
import 'package:flutter_test/flutter_test.dart';
import 'support/fake_api.dart';
import 'support/staff_api.dart';

void main() {
  late SessionController app;
  late FakeApi api;
  Future<void> start() =>
      app.signIn(Origin.owner, 'test@example.invalid', 'synthetic');
  Future<void> open() async {
    await start();
    await app.select(personal);
    await app.open(Area.properties);
  }

  setUp(() {
    api = FakeApi();
    app = SessionController(api, clock: () => api.now);
    addTearDown(app.dispose);
  });
  test(
    'MFA cannot be bypassed with a workspace ID or another method',
    () async {
      api.challenge = true;
      await start();
      expect(app.screen, PortalScreen.challenge);
      await app.select(personal);
      await app.verify('EMAIL', '000001');
      expect(app.problem, Problem.invalid);
      await app.verify('TOTP', '000002');
      expect(app.problem, Problem.challenge);
      expect(api.lists, 0);
      await app.verify('TOTP', '000001');
      expect(app.screen, PortalScreen.chooser);
      expect(api.lists, 1);
    },
  );
  test(
    'enrollment receipt never grants access and disabled actions never run',
    () async {
      app.configure(Enrollment.invitation);
      expect(app.enrollment, isNull);
      app.configure(Enrollment.register);
      await app.register(
        const Registration(
          Origin.business,
          'A',
          'test@example.invalid',
          'synthetic',
          'B',
        ),
      );
      expect(app.receipt!.status, 'PENDING_VERIFICATION');
      expect(api.lists, 0);
      app.configure(null);
      await start();
      app.configure(Enrollment.invitation);
      await app.enroll();
      expect(app.receipt, isNull);
      expect(app.current, isNull);
    },
  );
  test(
    'replacing a workspace wipes search, records, selection, drafts and upload references',
    () async {
      await open();
      final old = app.scope!;
      app.search('home');
      old.saveDraft('note', 'personal');
      old.addUploadReference('image');
      await app.readProperty(home);
      expect(old.selected?.version, 2);
      expect(old.properties?.single.id, home);
      expect(old.query, 'home');
      expect(old.draft('note'), 'personal');
      expect(old.uploadReferences, {'image'});
      await app.chooseWorkspace();
      expect(app.scope, isNull);
      old.saveDraft('note', 'late');
      old.addUploadReference('late');
      expect(old.draft('note'), isNull);
      expect(old.uploadReferences, isEmpty);
      expect(old.query, isEmpty);
      expect(old.properties, isNull);
      expect(old.selected, isNull);
      await app.select(business);
      await app.open(Area.properties);
      expect(app.scope!.properties!.single.id, office);
      await app.readProperty(home);
      expect(app.problem, Problem.denied);
      expect(app.scope, isNull);
    },
  );
  test('forged or inactive workspace does not reach switch', () async {
    api.listed = [workspace(personal, status: 'SUSPENDED')];
    await start();
    await app.select(personal);
    expect(app.problem, Problem.denied);
    expect(api.switches, 0);
    await app.select(business);
    expect(api.switches, 0);
  });
  test('cross-scoped switch reply fails closed', () async {
    await start();
    api.overrideWorkspace = business;
    await app.select(personal);
    expect(app.problem, Problem.revoked);
    expect(app.screen, PortalScreen.signIn);
  });
  test(
    'an expired scoped read rotates once, write never replays automatically',
    () async {
      await start();
      await app.select(personal);
      api.readFailure = Problem.expired;
      await app.open(Area.properties);
      expect(api.rotations, 1);
      expect(api.reads, 2);
      expect(app.scope!.properties!.single.id, home);
      await app.chooseWorkspace();
      api.switchFailure = Problem.expired;
      await app.select(business);
      expect(api.switches, 2);
      expect(api.rotations, 1);
      expect(app.screen, PortalScreen.signIn);
    },
  );
  test('uncertain token rotation forces interactive authentication', () async {
    await open();
    api.now = api.now.add(const Duration(minutes: 10));
    api.rotationFailure = Problem.network;
    await app.open(Area.properties);
    expect(app.problem, Problem.expired);
    expect(app.screen, PortalScreen.signIn);
    expect(app.scope, isNull);
    expect(api.reads, 1);
  });
  test('successful refresh for a different scope is discarded', () async {
    await open();
    api.now = api.now.add(const Duration(minutes: 10));
    api.overrideWorkspace = business;
    await app.open(Area.properties);
    expect(app.problem, Problem.contract);
    expect(app.scope, isNull);
  });
  test(
    'network outage permits explicit retry without stale data or silent fallback',
    () async {
      api.listFailure = Problem.network;
      await start();
      expect(app.problem, Problem.network);
      expect(app.workspaces, isEmpty);
      api.listFailure = null;
      await app.chooseWorkspace();
      await app.select(personal);
      await app.open(Area.properties);
      api.readFailure = Problem.network;
      await app.open(Area.properties);
      expect(app.scope!.properties, isNull);
      expect(app.problem, Problem.network);
      await app.open(Area.properties);
      expect(app.scope!.properties!.single.id, home);
      api.readFailure = Problem.revoked;
      await app.open(Area.properties);
      expect(app.scope, isNull);
      expect(app.workspaces, isEmpty);
      expect(app.problem, Problem.revoked);
    },
  );
  test(
    'logout ignores a delayed scoped read even after another login',
    () async {
      await open();
      api.deferred = Completer();
      final loading = app.open(Area.properties);
      await app.logout();
      await start();
      await app.select(business);
      api.deferred!.complete([const PropertySummary(home, 'VERIFIED', 1)]);
      await loading;
      expect(app.scope!.workspaceId, business);
      expect(app.scope!.properties, isNull);
    },
  );
  test(
    'unconfirmed logout revocation is disclosed and local state purged',
    () async {
      await open();
      api.failedLogout = true;
      await app.logout();
      expect(app.scope, isNull);
      expect(app.problem, Problem.logout);
    },
  );
  test(
    'cold link and recipient-bound navigation require explicit selection',
    () async {
      const path = 'cosmicforge-po://workspace/$personal/properties';
      const org = 'cosmicforge-po://workspace/$business/organisation';
      expect(await app.handleLink(path), isTrue);
      await start();
      expect(app.scope, isNull);
      await app.select(personal);
      expect(app.area, Area.properties);
      expect(
        await app.handleLink(
          'cosmicforge-po://workspace/$personal/organisation',
        ),
        isFalse,
      );
      expect(
        await app.handlePush({'link': org, 'recipient_account_id': office}),
        isFalse,
      );
      expect(
        await app.handlePush({'link': org, 'recipient_account_id': account}),
        isTrue,
      );
      expect(app.screen, PortalScreen.chooser);
      expect(api.switches, 1);
      await app.select(business);
      expect(app.area, Area.organisation);
      await app.logout();
      expect(
        await app.handlePush({'link': org, 'recipient_account_id': account}),
        isFalse,
      );
    },
  );
  test(
    'untrusted links reject credentials, unexpected paths, traversal and unknown authority',
    () async {
      for (final suffix in [
        '../settings',
        'finance',
        'properties#token',
        'properties?workspace_id=$business',
        'settings/',
        '%70roperties',
        'settings\n',
      ]) {
        expect(
          await app.handleLink('cosmicforge-po://workspace/$personal/$suffix'),
          isFalse,
          reason: suffix,
        );
      }
      expect(
        await app.handleLink(
          'cosmicforge-po://$account@workspace/$personal/settings',
        ),
        isFalse,
      );
      expect(
        await app.handleLink('cosmicforge-po://workspace/$office/settings'),
        isTrue,
      );
      await start();
      expect(app.problem, Problem.denied);
      expect(app.destination, isNull);
      expect(api.switches, 0);
    },
  );
  test('suspension and revocation immediately isolate prior data', () async {
    await open();
    app.suspend();
    expect(app.screen, PortalScreen.chooser);
    expect(app.scope, isNull);
    expect(app.workspaces, isEmpty);
    api.listed = [workspace(business)];
    await app.chooseWorkspace();
    expect(app.workspaces.single.id, business);
    app.revoke();
    expect(app.screen, PortalScreen.signIn);
    expect(app.problem, Problem.revoked);
  });

  test(
    'link requires a distinct origin, MFA and consent, then reloads grants independently',
    () async {
      await start();
      expect(api.bootstrapped, isFalse);
      app.startAttach();
      expect(app.secondaryOrigin, Origin.business);
      await app.signIn(Origin.owner, 'same@example.invalid', 'synthetic');
      expect(app.screen, PortalScreen.secondarySignIn);
      api.challenge = true;
      await app.signIn(Origin.business, 'other@example.invalid', 'synthetic');
      expect(app.screen, PortalScreen.challenge);
      await app.attach(consent: true);
      expect(api.links, 0);
      await app.verify('TOTP', '000001');
      expect(app.screen, PortalScreen.businessSelection);
      await app.selectOrganisation(home);
      expect(app.screen, PortalScreen.businessSelection);
      await app.selectOrganisation(office);
      expect(app.screen, PortalScreen.consent);
      await app.attach(consent: false);
      expect(api.links, 0);
      api.listed = [];
      await app.attach(consent: true);
      expect(app.screen, PortalScreen.chooser);
      expect(api.links, 1);
      expect(api.exchanges, 1);
      expect(api.lists, 2);
      expect(app.workspaces, isEmpty);
      expect(app.linked, isTrue);
      expect(app.scope, isNull);
    },
  );
  test(
    'cancelled or unconfirmed link cannot be replayed and yields no membership',
    () async {
      await app.signIn(
        Origin.business,
        'first@example.invalid',
        'synthetic',
        createAccount: true,
      );
      await app.selectOrganisation(office);
      expect(api.bootstrapped, isTrue);
      app.startAttach();
      await start();
      await app.cancelAttach();
      expect(api.links, 0);
      app.startAttach();
      await start();
      api.linkFailure = Problem.network;
      await app.attach(consent: true);
      expect(app.problem, Problem.network);
      expect(app.linked, isFalse);
      expect(app.workspaces, isEmpty);
      await app.attach(consent: true);
      expect(api.links, 1);
      expect(app.scope, isNull);
    },
  );

  test(
    'a different membership revision returned at confirmation forces sign-in',
    () async {
      await start();
      api.listed = [workspace(personal, revision: 2)];
      await app.select(personal);
      expect(app.scope, isNull);
      expect(app.problem, Problem.revoked);
      expect(app.screen, PortalScreen.signIn);
    },
  );

  test(
    'a revoked origin property purges the filtered record and list',
    () async {
      await open();
      final scoped = app.scope!;
      await app.readProperty(home);
      await app.readDetails();
      expect(scoped.details?.kind, WorkspaceKind.individual);
      expect(scoped.details?.id, home);
      api.detailFailure = Problem.denied;
      await app.readDetails();
      expect(app.scope, isNull);
      expect(scoped.properties, isNull);
      expect(scoped.details, isNull);
      expect(scoped.selected, isNull);
      expect(app.problem, Problem.denied);
    },
  );

  test(
    'import requires exact source proof and reloads membership before manual switch',
    () async {
      await start();
      app.configure(Enrollment.organisation);
      await app.enroll();
      expect(api.imports, 0);
      app.configure(Enrollment.personal);
      await app.enroll();
      expect(api.imports, 1);
      expect(api.lists, 2);
      expect(app.scope, isNull);
      app.configure(Enrollment.personal);
      api.listed = [];
      await app.enroll();
      expect(app.problem, Problem.denied);
      expect(app.workspaces, isEmpty);
    },
  );

  test(
    'import ignores unconfirmed entries, checks origin and displays the re-read grant only',
    () async {
      await open();
      await app.importProperty(office, confirmed: false);
      await app.importProperty('invalid', confirmed: true);
      expect(api.propertyImports, 0);
      await app.importProperty(office, confirmed: true);
      expect(api.propertyImports, 1);
      expect(api.reads, 2);
      expect(app.scope!.selected!.id, home);
      expect(app.scope!.selected!.version, 2);
      await app.chooseWorkspace();
      await app.select(business);
      await app.open(Area.properties);
      await app.importProperty(home, confirmed: true);
      expect(api.propertyImports, 1);
      expect(app.scope!.selected, isNull);
    },
  );
  test('expired property import never rotates and replays', () async {
    await open();
    api.importFailure = Problem.expired;
    await app.importProperty(office, confirmed: true);
    expect(api.propertyImports, 1);
    expect(api.rotations, 0);
    expect(app.screen, PortalScreen.signIn);
  });
  group('Invited Business staff', () {
    late StaffApi staff;
    late SessionController client;
    Future<void> login() =>
        client.signIn(Origin.business, 'staff@fixture.invalid', 'synthetic');
    const provisional = StaffInvite.provisional(
      invitationCode,
      'Staff',
      'password',
    );
    const existing = StaffInvite.existing(invitationCode);
    setUp(() {
      staff = StaffApi();
      client = SessionController(staff, clock: () => staff.now);
      addTearDown(client.dispose);
    });
    test(
      'new staff accept once then sign in again without automatic grants',
      () async {
        client.configure(Enrollment.invitation);
        await client.acceptInvitation(provisional, confirmed: false);
        await client.acceptInvitation(existing, confirmed: true);
        expect(staff.accepted, 0);
        await client.acceptInvitation(provisional, confirmed: true);
        await client.acceptInvitation(provisional, confirmed: true);
        expect(staff.accepted, 1);
        expect(staff.existingLogin, isFalse);
        expect(client.receipt?.status, 'ACTIVE');
        expect(client.signedIn, isFalse);
        expect(client.organisations, isEmpty);
        expect(staff.exchanges, 0);
        expect(staff.imports, 0);
      },
    );
    test(
      'existing staff need original login and fresh MFA before manual workspace adoption',
      () async {
        staff.challenge = true;
        await login();
        client.configure(Enrollment.invitation);
        expect(client.enrollment, isNull);
        await client.verify('TOTP', '000001');
        client.configure(Enrollment.invitation);
        await client.acceptInvitation(provisional, confirmed: true);
        expect(staff.accepted, 0);
        await client.acceptInvitation(existing, confirmed: true);
        expect(staff.existingLogin, isTrue);
        expect(client.existingStaffLogin, isFalse);
        expect(client.organisations, isEmpty);
        expect(staff.exchanges, 0);
        client.configure(null);
        await login();
        await client.verify('TOTP', '000001');
        await client.selectOrganisation(office);
        client.configure(Enrollment.organisation);
        await client.enroll();
        expect(staff.imports, 1);
        expect(client.current, isNull);
        await client.select(business);
        expect(client.current?.role, 'STAFF');
        await client.open(Area.properties);
        expect(client.propertyOrigin, isNull);
        await client.importProperty(office, confirmed: true);
        expect(staff.propertyImports, 0);
      },
    );
    test(
      'a rejected or delayed invitation has no effect after revocation',
      () async {
        client.configure(Enrollment.invitation);
        staff.invitationFailure = Problem.invitation;
        await client.acceptInvitation(provisional, confirmed: true);
        expect(client.receipt, isNull);
        expect(client.problem, Problem.invitation);
        staff.invitationFailure = null;
        staff.pending = Completer<void>();
        final action = client.acceptInvitation(provisional, confirmed: true);
        client.revoke();
        staff.pending!.complete();
        await action;
        expect(client.receipt, isNull);
        expect(client.enrollment, isNull);
        expect(staff.exchanges, 0);
      },
    );
    test(
      'admission refresh cannot silently promote staff to representative',
      () async {
        await login();
        await client.selectOrganisation(office);
        client.configure(Enrollment.organisation);
        staff.listed = [
          const Workspace(
            id: business,
            title: 'Office',
            kind: WorkspaceKind.business,
            status: 'ACTIVE',
            role: 'REPRESENTATIVE',
            verification: 'VERIFIED',
            membershipVersion: 1,
          ),
        ];
        await client.enroll();
        expect(client.problem, Problem.denied);
        expect(client.workspaces, isEmpty);
        expect(staff.switches, 0);
      },
    );
    test(
      'authenticator setup blocks selection, requires confirmation, clears on background and re-login',
      () async {
        await login();
        client.beginSetup();
        await client.requestSetup('password');
        expect(client.setup, isNotNull);
        await client.selectOrganisation(office);
        expect(staff.exchanges, 0);
        await client.confirmSetup('wrong');
        expect(client.problem, Problem.challenge);
        expect(client.setup, isNotNull);
        client.suspend();
        expect(client.setup, isNull);
        expect(client.existingStaffLogin, isFalse);
        await login();
        client.beginSetup();
        await client.requestSetup('password');
        await client.confirmSetup('000001');
        expect(client.recovery, isNotEmpty);
        expect(client.setup, isNull);
        client.finishSetup();
        expect(client.recovery, isEmpty);
        expect(client.screen, PortalScreen.signIn);
        expect(staff.exchanges, 0);
      },
    );
  });
}
