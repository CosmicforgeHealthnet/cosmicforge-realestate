import 'package:flutter/material.dart';
import 'portfolio_home.dart';

abstract interface class GuideOwner {
  TaskGuide get tour;
}

enum GuidePath {
  request('Request a professional quote', [
    (
      'service',
      'Choose a service',
      'Check the firm, location and service description before sharing a brief.',
    ),
    (
      'brief',
      'Check availability',
      'Choose Request a quote on a service accepting new work.',
    ),
    (
      'send',
      'Describe the work',
      'Choose a registered property, explain the work and check your details. Sending the brief does not authorise payment.',
    ),
  ]),
  review('Review a professional quote', [
    (
      'requests',
      'Open your requests',
      'Choose My quote requests to find your earlier briefs.',
    ),
    (
      'request-item',
      'Choose a request',
      'Expand the brief and select Review request to read correspondence, scope and conflict checks.',
    ),
    (
      'terms',
      'Read the terms',
      'Check revision, expiry, cancellation and reliance terms. You can ask for clarification without accepting.',
    ),
  ]),
  mandate('Check a professional mandate', [
    (
      'mandates',
      'Open mandates',
      'Find agreements created after accepting a quote.',
    ),
    (
      'mandate-item',
      'Choose an agreement',
      'Open a mandate to check whether the professional accepted and who is on the team.',
    ),
    (
      'mandate-terms',
      'Review the engagement',
      'Compare the fee and the separate expense limit. Read proposed changes before deciding.',
    ),
  ]),
  appointment("Request a manager appointment", [
    (
      "pm-find",
      "Find a manager",
      "Open the manager directory. Search by location and service.",
    ),
    (
      "pm-profile",
      "Compare managers",
      "Open a profile to inspect regions, experience and services.",
    ),
    (
      "pm-prices",
      "Compare published packages",
      "Read the included services, exclusions and prices.",
    ),
    (
      "pm-package",
      "Choose a package",
      "Select the package and region that match your property.",
    ),
    (
      "pm-property",
      "Select your property",
      "Check the property reference before continuing.",
    ),
    (
      "pm-lock",
      "Request a quote",
      "Choose the billing date, term, units and optional extras. Lock the price for review.",
    ),
    (
      "pm-request",
      "Review the request",
      "Check the amounts, expiry and cancellation terms. Only request an appointment if you agree. Signing the agreement is a separate decision.",
    ),
  ]),
  report("Review a manager report", [
    ("pm-sites", "Choose property", "Open the list of properties you manage."),
    (
      "pm-site",
      "Check the property",
      "Select the property whose reports you need.",
    ),
    (
      "pm-reports",
      "Find submitted reports",
      "Open Manager reports. A manager must submit the report before it appears.",
    ),
    (
      "pm-read",
      "Choose the reporting period",
      "Open the report and compare its dates with your mandate.",
    ),
    (
      "pm-summary",
      "Review the findings",
      "Check the evidence, freshness and comments. Respond only if you wish to acknowledge, comment or escalate.",
    ),
  ]);

  const GuidePath(this.title, this.steps);
  final String title;
  final List<(String, String, String)> steps;
}

enum GuideMode { live, paused, skipped, complete }

class TaskGuide extends ChangeNotifier {
  TaskGuide(this.guide, {this.manager = false}) {
    route = paths.first;
    for (final path in paths) {
      final v = guide?.store.getString(key(path))?.split('/');
      if (v == null || v.length != 2) {
        continue;
      }
      final n = int.tryParse(v[1]);
      if (n == null || n < 0 || n >= path.steps.length) {
        continue;
      }
      if (v.first == 'complete') {
        done.add(path);
      }
      if (v.first == 'live' || v.first == 'paused') {
        route = path;
        stage = n;
        mode = GuideMode.paused;
      }
    }
  }
  final WorkspaceGuide? guide;
  final bool manager;
  List<GuidePath> get paths => manager
      ? const [GuidePath.appointment, GuidePath.report]
      : const [GuidePath.request, GuidePath.review, GuidePath.mandate];
  final done = <GuidePath>{};
  final targets = <String, BuildContext>{};
  GuidePath route = GuidePath.request;
  GuideMode mode = GuideMode.skipped;
  int stage = 0;
  int? preview;
  void browse(int index) {
    if (index < 0 || index >= route.steps.length) return;
    preview = index == stage ? null : index;
    notifyListeners();
  }

  bool pending = false, closed = false;
  BuildContext? current;
  String key(GuidePath path) =>
      '${guide?.prefix}.${manager ? 'manager' : 'professional'}.1.${path.name}';
  bool get live => mode == GuideMode.live;

  void save() {
    guide?.store.setString(key(route), '${mode.name}/$stage');
    notifyListeners();
  }

  void start(GuidePath path) {
    if (mode == GuideMode.paused && path != route) {
      guide?.store.setString(
        key(route),
        done.contains(route) ? 'complete/0' : 'skipped/0',
      );
    }
    if (route != path || mode != GuideMode.paused) {
      stage = 0;
    }
    route = path;
    change(GuideMode.live);
  }

  void change(GuideMode value) {
    mode = value;
    preview = null;
    current = null;
    if (value == GuideMode.complete) {
      done.add(route);
    }
    save();
    scan();
  }

  void reveal() {
    final c = current;
    if (c != null && c.mounted) {
      Scrollable.ensureVisible(
        c,
        alignment: .3,
        duration: MediaQuery.disableAnimationsOf(c)
            ? Duration.zero
            : const Duration(milliseconds: 200),
      );
    }
  }

  void scan() {
    if (!live || pending || closed) {
      return;
    }
    pending = true;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      pending = false;
      if (closed || !live) {
        return;
      }
      final i = route.steps.lastIndexWhere(
        (step) => targets[step.$1]?.mounted == true,
      );
      final next = i < 0 ? null : targets[route.steps[i].$1];
      if (next == current && (i < 0 || i == stage)) {
        return;
      }
      current = next;
      preview = null;
      if (i >= 0) {
        stage = i;
      }
      save();
      reveal();
    });
  }

  @override
  void dispose() {
    closed = true;
    targets.clear();
    current = null;
    super.dispose();
  }
}

TaskGuide _findTour(BuildContext context) {
  TaskGuide? result;
  context.visitAncestorElements((element) {
    if (element is StatefulElement && element.state is GuideOwner) {
      result = (element.state as GuideOwner).tour;
      return false;
    }
    return true;
  });
  return result!;
}

class GuideSpot extends StatefulWidget {
  const GuideSpot(this.id, this.child, {super.key});
  final String id;
  final Widget child;
  @override
  State<GuideSpot> createState() => GuideSpotState();
}

class GuideSpotState extends State<GuideSpot> {
  late final TaskGuide tour;
  @override
  void initState() {
    super.initState();
    tour = _findTour(context);
    tour.targets[widget.id] = context;
    tour.scan();
  }

  @override
  void didUpdateWidget(GuideSpot oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (widget.id != oldWidget.id) {
      detach(oldWidget.id);
      tour.targets[widget.id] = context;
      tour.scan();
    }
  }

  void detach(String id) {
    if (tour.targets[id] == context) {
      tour.targets.remove(id);
    }
    tour.scan();
  }

  @override
  void dispose() {
    detach(widget.id);
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => ListenableBuilder(
    listenable: tour,
    child: widget.child,
    builder: (ctx, child) {
      final active = tour.live && tour.current == context;
      return Semantics(
        hint: active ? 'Current guide step' : null,
        child: Container(
          padding: const EdgeInsets.all(4),
          foregroundDecoration: active
              ? BoxDecoration(
                  border: Border.all(
                    width: 2,
                    color: Theme.of(context).colorScheme.primary,
                  ),
                  borderRadius: BorderRadius.circular(12),
                )
              : null,
          child: child,
        ),
      );
    },
  );
}

class TaskGuideBar extends StatelessWidget {
  const TaskGuideBar(this.tour, this.staff, {super.key});
  final TaskGuide tour;
  final bool staff;

  Future<void> choose(BuildContext context) async {
    final path = await showModalBottomSheet<GuidePath>(
      context: context,
      useSafeArea: true,
      showDragHandle: true,
      builder: (ctx) => SafeArea(
        child: ListView(
          shrinkWrap: true,
          children: [
            ListTile(
              title: Text(
                tour.manager
                    ? 'Work with property managers'
                    : 'Work with professionals',
                style: Theme.of(ctx).textTheme.titleLarge,
              ),
              subtitle: const Text(
                'Follow the highlighted controls. You decide which records to open and whether to send a request.',
              ),
            ),
            for (final path in tour.paths)
              ListTile(
                title: Text(path.title),
                leading: Icon(
                  tour.done.contains(path)
                      ? Icons.replay
                      : Icons.route_outlined,
                ),
                subtitle: tour.done.contains(path)
                    ? const Text('Replay')
                    : null,
                onTap: () => Navigator.pop(ctx, path),
              ),
          ],
        ),
      ),
    );
    if (path != null && context.mounted) {
      tour.start(path);
    }
  }

  @override
  Widget build(BuildContext context) => ListenableBuilder(
    listenable: tour,
    builder: (context, _) {
      final position = tour.preview ?? tour.stage;
      final (_, title, text) = tour.route.steps[position];
      return Material(
        elevation: 3,
        color: Theme.of(context).colorScheme.surface,
        child: ConstrainedBox(
          constraints: BoxConstraints(
            maxHeight: MediaQuery.sizeOf(context).height * .33,
          ),
          child: SingleChildScrollView(
            padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 4),
            child: tour.live
                ? Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      Semantics(
                        liveRegion: true,
                        child: Text(
                          '${tour.preview == null ? "" : "Preview · "}${position + 1} of ${tour.route.steps.length} · $title',
                          style: Theme.of(context).textTheme.titleMedium,
                        ),
                      ),
                      Text(text),
                      if (staff)
                        const Text(
                          'Stay within your company permissions. Contact your representative for access.',
                        ),
                      if (tour.current == null)
                        Text(
                          tour.manager
                              ? 'No matching control here. Check your records and access, or return to the manager directory.'
                              : 'No matching control here. Check your records and access, or return to the directory. Requests without quotes have no terms to review.',
                        ),
                      Wrap(
                        children: [
                          TextButton(
                            onPressed: position > 0
                                ? () => tour.browse(position - 1)
                                : null,
                            child: const Text('Back a step'),
                          ),
                          TextButton(
                            onPressed: position + 1 < tour.route.steps.length
                                ? () => tour.browse(position + 1)
                                : null,
                            child: const Text('Next step'),
                          ),
                          if (tour.preview != null)
                            TextButton(
                              onPressed: () => tour.browse(tour.stage),
                              child: const Text('Return to current step'),
                            )
                          else if (tour.current != null)
                            TextButton(
                              onPressed: tour.reveal,
                              child: const Text('Find step'),
                            ),
                          if (tour.preview == null &&
                              tour.current != null &&
                              tour.route != GuidePath.request &&
                              tour.route != GuidePath.appointment &&
                              tour.stage == tour.route.steps.length - 1)
                            TextButton(
                              onPressed: () => tour.change(GuideMode.complete),
                              child: const Text('Finish review'),
                            ),
                          TextButton(
                            onPressed: () => tour.change(GuideMode.paused),
                            child: const Text('Pause guide'),
                          ),
                          TextButton(
                            onPressed: () => tour.change(GuideMode.skipped),
                            child: const Text('Skip guide'),
                          ),
                        ],
                      ),
                    ],
                  )
                : Wrap(
                    crossAxisAlignment: WrapCrossAlignment.center,
                    children: [
                      TextButton.icon(
                        icon: const Icon(Icons.route_outlined),
                        onPressed: () => choose(context),
                        label: Text(
                          tour.manager
                              ? 'Manager guides'
                              : 'Professional guides',
                        ),
                      ),
                      if (tour.mode == GuideMode.complete)
                        Semantics(
                          liveRegion: true,
                          child: const Text('Guide complete'),
                        ),
                      if (tour.mode == GuideMode.paused)
                        TextButton(
                          onPressed: () => tour.start(tour.route),
                          child: const Text('Resume guide'),
                        ),
                    ],
                  ),
          ),
        ),
      );
    },
  );
}

Widget guideFirst(bool enabled, String id, Widget child) =>
    enabled ? GuideSpot(id, child) : child;
