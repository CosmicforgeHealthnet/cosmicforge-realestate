part of 'professional_services.dart';

enum _Path {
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
  ]);

  const _Path(this.title, this.steps);
  final String title;
  final List<(String, String, String)> steps;
}

enum _Mode { live, paused, skipped, complete }

class _Tour extends ChangeNotifier {
  _Tour(this.guide) {
    for (final path in _Path.values) {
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
        mode = _Mode.paused;
      }
    }
  }
  final WorkspaceGuide? guide;
  final done = <_Path>{};
  final targets = <String, BuildContext>{};
  _Path route = _Path.request;
  _Mode mode = _Mode.skipped;
  int stage = 0;
  bool pending = false, closed = false;
  BuildContext? current;
  String key(_Path path) => '${guide?.prefix}.professional.1.${path.name}';
  bool get live => mode == _Mode.live;

  void save() {
    guide?.store.setString(key(route), '${mode.name}/$stage');
    notifyListeners();
  }

  void start(_Path path) {
    if (mode == _Mode.paused && path != route) {
      guide?.store.setString(
        key(route),
        done.contains(route) ? 'complete/0' : 'skipped/0',
      );
    }
    if (route != path || mode != _Mode.paused) {
      stage = 0;
    }
    route = path;
    change(_Mode.live);
  }

  void change(_Mode value) {
    mode = value;
    current = null;
    if (value == _Mode.complete) {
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

class _Spot extends StatefulWidget {
  const _Spot(this.id, this.child);
  final String id;
  final Widget child;
  @override
  State<_Spot> createState() => _SpotState();
}

class _SpotState extends State<_Spot> {
  late final _Tour tour;
  @override
  void initState() {
    super.initState();
    tour = context.findAncestorStateOfType<_ProfessionalServicesState>()!.tour;
    tour.targets[widget.id] = context;
    tour.scan();
  }

  @override
  void didUpdateWidget(_Spot oldWidget) {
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

class _TourBar extends StatelessWidget {
  const _TourBar(this.tour, this.staff);
  final _Tour tour;
  final bool staff;

  Future<void> choose(BuildContext context) async {
    final path = await showModalBottomSheet<_Path>(
      context: context,
      useSafeArea: true,
      showDragHandle: true,
      builder: (ctx) => SafeArea(
        child: ListView(
          shrinkWrap: true,
          children: [
            ListTile(
              title: Text(
                'Work with professionals',
                style: Theme.of(ctx).textTheme.titleLarge,
              ),
              subtitle: const Text(
                'Follow the highlighted controls. You decide which records to open and whether to send a request.',
              ),
            ),
            for (final path in _Path.values)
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
      final (_, title, text) = tour.route.steps[tour.stage];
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
                          '${tour.stage + 1} of ${tour.route.steps.length} · $title',
                          style: Theme.of(context).textTheme.titleMedium,
                        ),
                      ),
                      Text(text),
                      if (staff)
                        const Text(
                          'Stay within your company permissions. Contact your representative for access.',
                        ),
                      if (tour.current == null)
                        const Text(
                          'No matching control here. Check your records and access, or return to the directory. Requests without quotes have no terms to review.',
                        ),
                      Wrap(
                        children: [
                          if (tour.current != null)
                            TextButton(
                              onPressed: tour.reveal,
                              child: const Text('Find step'),
                            ),
                          if (tour.current != null &&
                              tour.route != _Path.request &&
                              tour.stage == tour.route.steps.length - 1)
                            TextButton(
                              onPressed: () => tour.change(_Mode.complete),
                              child: const Text('Finish review'),
                            ),
                          TextButton(
                            onPressed: () => tour.change(_Mode.paused),
                            child: const Text('Pause guide'),
                          ),
                          TextButton(
                            onPressed: () => tour.change(_Mode.skipped),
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
                        label: const Text('Professional guides'),
                      ),
                      if (tour.mode == _Mode.complete)
                        Semantics(
                          liveRegion: true,
                          child: const Text('Guide complete'),
                        ),
                      if (tour.mode == _Mode.paused)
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
