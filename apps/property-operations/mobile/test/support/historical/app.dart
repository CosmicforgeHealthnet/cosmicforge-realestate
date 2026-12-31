import 'dart:async';

import 'package:cosmicforge_owner/core/theme/owner_theme.dart';
import 'package:flutter/material.dart';
import 'enrollment.dart';

import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:cosmicforge_property_operations/src/session_controller.dart';
import 'sign_in.dart';
import 'package:cosmicforge_property_operations/src/workspaces.dart';
import 'staff_entry.dart';

class PropertyApp extends StatefulWidget {
  const PropertyApp({
    super.key,
    required this.api,
    this.initialLink,
    this.pushEvents,
  });
  final PortalApi api;
  final String? initialLink;
  // A platform adapter may provide a stream of already authenticated messages.
  // The controller additionally checks the active account and workspace.
  final Stream<Map<String, Object?>>? pushEvents;
  @override
  State<PropertyApp> createState() => _PropertyAppState();
}

class _PropertyAppState extends State<PropertyApp> with WidgetsBindingObserver {
  late final SessionController session;
  StreamSubscription<Map<String, Object?>>? subscription;
  ThemeMode theme = ThemeMode.system;
  bool covered = false;

  @override
  void initState() {
    super.initState();
    session = SessionController(widget.api);
    WidgetsBinding.instance.addObserver(this);
    final route =
        widget.initialLink ??
        WidgetsBinding.instance.platformDispatcher.defaultRouteName;
    if (route != '/') unawaited(session.handleLink(route));
    subscription = widget.pushEvents?.listen(session.handlePush);
  }

  @override
  Future<bool> didPushRouteInformation(RouteInformation info) async {
    if (info.uri.scheme != 'cosmicforge-po') return false;
    await session.handleLink(info.uri.toString());
    return true;
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.inactive &&
            (session.current != null ||
                session.settingUp ||
                session.enrollment == Enrollment.invitation) ||
        state == AppLifecycleState.paused ||
        state == AppLifecycleState.hidden) {
      if (!covered) {
        session.suspend();
        setState(() => covered = true);
      }
    } else if (state == AppLifecycleState.resumed && covered) {
      setState(() => covered = false);
      if (session.screen == PortalScreen.chooser) {
        unawaited(session.chooseWorkspace());
      }
    }
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    subscription?.cancel();
    session.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => MaterialApp(
    title: 'Property Operations',
    theme: ownerTheme(Brightness.light),
    darkTheme: ownerTheme(Brightness.dark),
    themeMode: theme,
    debugShowCheckedModeBanner: false,
    initialRoute: '/',
    home: ListenableBuilder(
      listenable: session,
      builder: (context, _) {
        if (covered) return const Scaffold();
        final signedIn = session.signedIn;
        final content =
            session.enrollment == Enrollment.invitation && session.supportsStaff
            ? InvitationPanel(session: session)
            : session.settingUp
            ? AuthenticatorPanel(session: session)
            : session.enrollment == null
            ? switch (session.screen) {
                PortalScreen.signIn ||
                PortalScreen.secondarySignIn => SignInPanel(session: session),
                PortalScreen.consent => LinkReview(session: session),
                PortalScreen.businessSelection => OrganisationPicker(
                  session: session,
                ),
                PortalScreen.challenge => ChallengePanel(session: session),
                PortalScreen.chooser => WorkspacePicker(session: session),
                PortalScreen.workspace => WorkspacePanel(
                  key: ValueKey(session.scope!),
                  session: session,
                  theme: theme,
                  onTheme: (value) => setState(() => theme = value),
                ),
              }
            : EnrollmentPanel(
                session: session,
                key: ValueKey(session.enrollment),
              );
        final inner = session.current != null && session.area != Area.dashboard;
        return PopScope(
          canPop:
              !inner &&
              session.enrollment == null &&
              !session.attaching &&
              !session.settingUp,
          onPopInvokedWithResult: (popped, result) {
            if (!popped && session.settingUp && session.recovery.isEmpty) {
              session.finishSetup();
            }
            if (!popped && session.attaching) unawaited(session.cancelAttach());
            if (!popped && inner) unawaited(session.open(Area.dashboard));
            if (!popped && session.enrollment != null) session.configure(null);
          },
          child: Scaffold(
            appBar: AppBar(
              titleSpacing: 20,
              leading: inner
                  ? IconButton(
                      icon: const Icon(Icons.arrow_back),
                      tooltip: 'Back to overview',
                      onPressed: session.busy
                          ? null
                          : () => session.open(Area.dashboard),
                    )
                  : null,
              title: const Text(
                'Property Operations',
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
              ),
              actions: [
                if (session.current != null)
                  IconButton(
                    onPressed: session.busy ? null : session.chooseWorkspace,
                    tooltip: 'Switch workspace',
                    icon: const Icon(Icons.swap_horiz_rounded),
                  ),
                if (signedIn)
                  IconButton(
                    onPressed: session.logout,
                    tooltip: 'Sign out',
                    icon: const Icon(Icons.logout_outlined),
                  ),
              ],
            ),
            body: SafeArea(
              child: Column(
                children: [
                  if (session.busy) const LinearProgressIndicator(),
                  if (session.problem case final problem?)
                    Semantics(
                      liveRegion: true,
                      child: Container(
                        width: double.infinity,
                        color: Theme.of(context).colorScheme.errorContainer,
                        padding: const EdgeInsets.symmetric(
                          horizontal: 22,
                          vertical: 14,
                        ),
                        child: Text(
                          problem.message,
                          style: TextStyle(
                            color: Theme.of(
                              context,
                            ).colorScheme.onErrorContainer,
                          ),
                        ),
                      ),
                    ),
                  Expanded(
                    child: Align(
                      alignment: Alignment.topCenter,
                      child: ConstrainedBox(
                        constraints: const BoxConstraints(maxWidth: 720),
                        child: content,
                      ),
                    ),
                  ),
                ],
              ),
            ),
          ),
        );
      },
    ),
  );
}
