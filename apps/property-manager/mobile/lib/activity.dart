part of 'main.dart';

class ActivityChart extends StatefulWidget {
  const ActivityChart(this.days, this.open, {super.key});
  final List<P056ResultActivityItem> days;
  final ValueChanged<String> open;
  @override
  State<ActivityChart> createState() => _ActivityChartState();
}

class _ActivityChartState extends State<ActivityChart> {
  int period = 14, back = 0;
  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final complete = theme.brightness == Brightness.dark
        ? const Color(0xff79dbb0)
        : const Color(0xff136347);
    final created = theme.brightness == Brightness.dark
        ? const Color(0xfffac870)
        : const Color(0xff966013);
    final all = widget.days;
    if (all.length < period * 2) {
      return const Text('Daily activity is unavailable.');
    }
    final current = all.sublist(all.length - period),
        before = all.sublist(all.length - 2 * period, all.length - period);
    final selected = current[period - 1 - back];
    String date(P056ResultActivityItem p) =>
        DateFormat.MMMd().format(DateTime.parse(p.day));
    Widget metric(String name, bool done, Color colour) {
      int sum(List<P056ResultActivityItem> values) =>
          values.fold(0, (n, p) => n + (done ? p.completed : p.created));
      final total = sum(current), delta = total - sum(before);
      return Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(
            name,
            style: TextStyle(color: colour, fontWeight: FontWeight.w700),
          ),
          Text('$total', style: theme.textTheme.headlineSmall),
          Text(
            '${delta > 0 ? "+" : ""}$delta vs prior $period days',
            style: theme.textTheme.bodySmall,
          ),
        ],
      );
    }

    Widget link(bool done, P056ResultActivityItem p) {
      final label = done ? 'Completed' : 'Created';
      return TextButton(
        onPressed: () => widget.open('${label.toUpperCase()}@${p.day}'),
        child: Text('$label · ${done ? p.completed : p.created}'),
      );
    }

    return Card(
      child: Padding(
        padding: const EdgeInsets.all(16),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Wrap(
              alignment: WrapAlignment.spaceBetween,
              crossAxisAlignment: WrapCrossAlignment.center,
              children: [
                Text('Task activity', style: theme.textTheme.titleLarge),
                DropdownButton<int>(
                  value: period,
                  items: [
                    for (final n in [7, 14, 30])
                      DropdownMenuItem(value: n, child: Text('$n days')),
                  ],
                  onChanged: (n) => setState(() {
                    period = n ?? 14;
                    back = 0;
                  }),
                ),
              ],
            ),
            const SizedBox(height: 8),
            Wrap(
              spacing: 18,
              runSpacing: 10,
              children: [
                metric('Created', false, created),
                metric('Completed', true, complete),
              ],
            ),
            const SizedBox(height: 18),
            Semantics(
              label:
                  'Daily task activity. Solid line for completed tasks and dots for created tasks. Use the slider or daily list to explore.',
              image: true,
              child: LayoutBuilder(
                builder: (context, constraints) => GestureDetector(
                  onTapUp: (event) {
                    final width = constraints.maxWidth - 12;
                    if (width > 0) {
                      setState(
                        () => back =
                            period -
                            1 -
                            (((event.localPosition.dx - 6) / width) *
                                    (period - 1))
                                .round()
                                .clamp(0, period - 1),
                      );
                    }
                  },
                  child: CustomPaint(
                    size: const Size(double.infinity, 125),
                    painter: _TrendPaint(
                      current,
                      period - 1 - back,
                      created,
                      complete,
                      theme.dividerColor,
                    ),
                  ),
                ),
              ),
            ),
            Row(
              mainAxisAlignment: MainAxisAlignment.spaceBetween,
              children: [
                Flexible(child: Text(date(current.first))),
                Flexible(child: Text(date(current.last))),
              ],
            ),
            Slider(
              value: (period - 1 - back).toDouble(),
              min: 0,
              max: (period - 1).toDouble(),
              divisions: period - 1,
              label: date(selected),
              semanticFormatterCallback: (n) {
                final p = current[n.toInt()];
                return '${p.day} UTC, ${p.created} created, ${p.completed} completed';
              },
              onChanged: (v) => setState(() => back = period - 1 - v.toInt()),
            ),
            Semantics(
              liveRegion: true,
              child: Text(
                '${date(selected)} UTC',
                style: theme.textTheme.titleMedium,
              ),
            ),
            Wrap(children: [link(false, selected), link(true, selected)]),
            ExpansionTile(
              tilePadding: EdgeInsets.zero,
              title: const Text('Daily counts and definitions'),
              children: [
                const Text(
                  'Full UTC days in the current scope. Tasks may have been created before the selected period. Select a count to view its records.',
                ),
                for (final p in current.reversed)
                  Column(
                    children: [
                      const Divider(),
                      Text(p.day),
                      Wrap(children: [link(false, p), link(true, p)]),
                    ],
                  ),
              ],
            ),
          ],
        ),
      ),
    );
  }
}

class _TrendPaint extends CustomPainter {
  _TrendPaint(this.points, this.index, this.created, this.completed, this.grid);
  final List<P056ResultActivityItem> points;
  final Color created, completed, grid;
  final int index;
  @override
  void paint(Canvas canvas, Size size) {
    double top = 2;
    for (final p in points) {
      if (p.created > top) top = p.created.toDouble();
      if (p.completed > top) top = p.completed.toDouble();
    }
    double x(int i) => 6 + (size.width - 12) * i / (points.length - 1);
    double y(int count) => size.height - 7 - (size.height - 14) * count / top;
    final guide = Paint()..color = grid;
    for (final step in [0.0, 0.5, 1.0]) {
      final dy = 7 + (size.height - 14) * step;
      canvas.drawLine(Offset(0, dy), Offset(size.width, dy), guide);
    }
    canvas.drawLine(Offset(x(index), 0), Offset(x(index), size.height), guide);
    for (final done in [false, true]) {
      final colour = done ? completed : created;
      final stroke = Paint()
        ..style = PaintingStyle.stroke
        ..strokeWidth = done ? 2.5 : 1.6
        ..color = colour
        ..strokeJoin = StrokeJoin.round;
      final line = Path();
      final fill = Paint()..color = colour;
      for (var i = 0; i < points.length; i++) {
        final p = points[i], dy = y(done ? p.completed : p.created);
        if (i == 0) {
          line.moveTo(x(i), dy);
        } else {
          line.lineTo(x(i), dy);
        }
        if (!done || i == index) {
          canvas.drawCircle(Offset(x(i), dy), i == index ? 5 : 3, fill);
        }
      }
      canvas.drawPath(line, stroke);
    }
  }

  @override
  bool shouldRepaint(_TrendPaint old) =>
      old.points != points ||
      old.index != index ||
      old.created != created ||
      old.completed != completed ||
      old.grid != grid;
}
