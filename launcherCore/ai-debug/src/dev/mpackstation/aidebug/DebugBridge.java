package dev.mpackstation.aidebug;

import com.google.gson.Gson;
import com.google.gson.JsonObject;
import com.google.gson.JsonParser;
import com.mojang.blaze3d.platform.NativeImage;
import net.minecraft.client.Minecraft;
import net.minecraft.client.MouseHandler;
import net.minecraft.client.Screenshot;
import net.minecraft.client.gui.components.AbstractWidget;
import net.minecraft.client.gui.components.events.ContainerEventHandler;
import net.minecraft.client.gui.components.events.GuiEventListener;
import net.minecraft.client.gui.screens.Screen;
import net.minecraft.commands.arguments.item.ItemInput;
import net.minecraft.core.Holder;
import net.minecraft.core.registries.BuiltInRegistries;
import net.minecraft.resources.ResourceLocation;
import net.minecraft.world.item.ItemStack;
import net.neoforged.api.distmarker.Dist;
import net.neoforged.fml.common.Mod;
import net.neoforged.neoforge.client.ClientHooks;
import net.neoforged.neoforge.client.event.RenderFrameEvent;
import net.neoforged.neoforge.common.NeoForge;

import java.io.IOException;
import java.net.InetAddress;
import java.net.InetSocketAddress;
import java.net.ServerSocket;
import java.net.Socket;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.StandardCopyOption;
import java.security.MessageDigest;
import java.util.ArrayList;
import java.util.Base64;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.UUID;
import java.util.concurrent.CompletableFuture;
import java.util.concurrent.ExecutionException;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.atomic.AtomicReference;
import java.util.function.Consumer;

@Mod(value = "mpack_ai_bridge", dist = Dist.CLIENT)
public final class DebugBridge {
    private static final Gson JSON = new Gson();
    private static final int REQUEST_LIMIT = 16 * 1024;
    private final AtomicReference<Request> pending = new AtomicReference<>();
    private Snapshot lastSnapshot;
    private volatile ClientState clientState = new ClientState(false, "", true, false);
    private volatile Map<String, ?> lastClick = Map.of();

    public DebugBridge() {
        String directory = System.getProperty("mpack.aiSession");
        if (directory == null) {
            return;
        }
        NeoForge.EVENT_BUS.addListener(this::rendered);
        Thread listener = new Thread(() -> listen(Path.of(directory)), "mPackStation AI debug");
        listener.setDaemon(true);
        listener.start();
    }

    private void listen(Path directory) {
        try (ServerSocket listener = new ServerSocket()) {
            JsonObject session = JsonParser.parseString(Files.readString(directory.resolve("session.json"))).getAsJsonObject();
            String token = session.get("token").getAsString();
            listener.bind(new InetSocketAddress(InetAddress.getByName("127.0.0.1"), 0));
            Path temporary = directory.resolve("endpoint.tmp");
            Files.writeString(temporary, JSON.toJson(Map.of(
                    "port", listener.getLocalPort(), "pid", ProcessHandle.current().pid())));
            Files.move(temporary, directory.resolve("endpoint.json"), StandardCopyOption.ATOMIC_MOVE);
            while (!Files.exists(directory.resolve("closed"))) {
                listener.setSoTimeout(1000);
                try (Socket socket = listener.accept()) {
                    socket.setSoTimeout(2000);
                    respond(socket, token);
                } catch (java.net.SocketTimeoutException ignored) {
                    // Check for a terminated managed session between requests.
                } catch (IOException exception) {
                    System.err.println("[mPackStation AI debug] Connection closed: " + exception.getMessage());
                }
            }
        } catch (Exception exception) {
            System.err.println("[mPackStation AI debug] Bridge failed: " + exception.getMessage());
        }
    }

    private void respond(Socket socket, String token) throws IOException {
        Map<String, ?> response;
        try {
            byte[] bytes = readLine(socket);
            JsonObject message = JsonParser.parseString(new String(bytes, StandardCharsets.UTF_8)).getAsJsonObject();
            if (!MessageDigest.isEqual(token.getBytes(StandardCharsets.UTF_8),
                    message.get("token").getAsString().getBytes(StandardCharsets.UTF_8))) {
                throw new IllegalArgumentException("Invalid debug session credentials");
            }
            String method = message.get("method").getAsString();
            if (method.equals("status")) {
                writeResponse(socket, status());
                return;
            }
            Request request = new Request(method, message.getAsJsonObject("arguments"), new CompletableFuture<>());
            if (!pending.compareAndSet(null, request)) {
                throw new IllegalStateException("The client already has a pending request");
            }
            try {
                response = request.result().get(12, TimeUnit.SECONDS);
            } catch (java.util.concurrent.TimeoutException timeout) {
                throw new IllegalStateException("The render thread did not accept the request in time. Observe again.");
            } finally {
                if (!request.result().isDone()) {
                    request.result().cancel(false);
                    pending.compareAndSet(request, null);
                }
            }
        } catch (Exception exception) {
            Throwable cause = exception instanceof ExecutionException ? exception.getCause() : exception;
            response = Map.of("error", cause.getMessage() == null ? cause.getClass().getSimpleName() : cause.getMessage());
        }
        writeResponse(socket, response);
    }

    private static void writeResponse(Socket socket, Map<String, ?> response) throws IOException {
        socket.getOutputStream().write((JSON.toJson(response) + "\n").getBytes(StandardCharsets.UTF_8));
    }

    private Map<String, ?> status() {
        ClientState state = clientState;
        return Map.of("ready", state.ready(), "screen", state.screen(), "loading", state.loading(),
                "inWorld", state.inWorld(), "lastClick", lastClick);
    }

    private static byte[] readLine(Socket socket) throws IOException {
        var input = new java.io.BufferedInputStream(socket.getInputStream());
        var bytes = new java.io.ByteArrayOutputStream();
        int value;
        while ((value = input.read()) != -1 && value != '\n') {
            if (bytes.size() >= REQUEST_LIMIT) {
                throw new IOException("Debug request exceeds 16 KiB");
            }
            bytes.write(value);
        }
        return bytes.toByteArray();
    }

    private void rendered(RenderFrameEvent.Post event) {
        Minecraft client = Minecraft.getInstance();
        ClientState state = clientState;
        String screen = screenName(client.screen);
        boolean loading = client.getOverlay() != null;
        boolean inWorld = client.level != null;
        if (!state.ready() || !screen.equals(state.screen()) || loading != state.loading() || inWorld != state.inWorld()) {
            clientState = new ClientState(true, screen, loading, inWorld);
        }
        Request request = pending.getAndSet(null);
        if (request == null || request.result().isCancelled()) {
            return;
        }
        try {
            request.result().complete(dispatch(client, request));
        } catch (Exception exception) {
            request.result().completeExceptionally(exception);
        }
    }

    private Map<String, ?> dispatch(Minecraft client, Request request) throws Exception {
        return switch (request.method()) {
            case "observe" -> observe(client);
            case "ui" -> ui(client, request.arguments());
            case "click" -> {
                click(client, request);
                yield null;
            }
            case "hover" -> hover(client, request.arguments());
            case "inventory" -> inventory(client);
            case "give_test_item" -> giveTestItem(client, request.arguments());
            case "stop" -> {
                client.stop();
                yield Map.of("stopping", true);
            }
            default -> WorldDebug.dispatch(client, request.method(), request.arguments());
        };
    }

    private Map<String, ?> observe(Minecraft client) throws IOException {
        String id = UUID.randomUUID().toString();
        View view = view(client);
        try (NativeImage frame = Screenshot.takeScreenshot(client.getMainRenderTarget())) {
            lastSnapshot = new Snapshot(id, client.screen, view, frame.getWidth(), frame.getHeight());
            return Map.of("observationId", id, "view", view, "imageWidth", frame.getWidth(),
                    "imageHeight", frame.getHeight(), "png", Base64.getEncoder().encodeToString(frame.asByteArray()),
                    "inWorld", client.level != null);
        }
    }

    private Map<String, ?> ui(Minecraft client, JsonObject args) {
        int limit = args.has("limit") ? args.get("limit").getAsInt() : 48;
        if (limit < 1 || limit > 200) {
            throw new IllegalArgumentException("UI node limit must be 1–200");
        }
        String filter = args.has("match") ? args.get("match").getAsString().strip().toLowerCase(Locale.ROOT) : "";
        View view = view(client);
        var target = client.getMainRenderTarget();
        String id = UUID.randomUUID().toString();
        lastSnapshot = new Snapshot(id, client.screen, view, target.width, target.height);
        List<Map<String, ?>> controls = new ArrayList<>();
        if (!view.loading()) {
            actionableNodes(view, view.nodes(), filter, controls);
        }
        return Map.of("observationId", id, "screen", view.screen(), "title", view.title(),
                "loading", view.loading(), "inWorld", client.level != null,
                "gui", List.of(view.guiWidth(), view.guiHeight()),
                "pixels", List.of(target.width, target.height),
                "total", controls.size(), "nodes", controls.stream().limit(limit).toList());
    }

    private static void actionableNodes(View view, List<Node> nodes, String filter, List<Map<String, ?>> result) {
        for (Node node : nodes) {
            if (!node.visible()) {
                continue;
            }
            if (node.enabled() && node.width() > 0 && node.height() > 0
                    && node.x() < view.guiWidth() && node.y() < view.guiHeight()
                    && (long) node.x() + node.width() > 0 && (long) node.y() + node.height() > 0
                    && (filter.isEmpty() || node.type().toLowerCase(Locale.ROOT).contains(filter)
                        || node.text().toLowerCase(Locale.ROOT).contains(filter)
                        || node.state().values().stream().anyMatch(value -> value.toString().contains(filter)))) {
                var description = new LinkedHashMap<String, Object>();
                description.put("id", node.id());
                description.put("type", node.type());
                if (!node.text().isBlank()) {
                    description.put("text", node.text());
                }
                if (!node.state().isEmpty()) {
                    description.put("state", node.state());
                }
                description.put("bounds", List.of(node.x(), node.y(), node.width(), node.height()));
                result.add(description);
            }
            actionableNodes(view, node.children(), filter, result);
        }
    }

    private Snapshot currentObservation(Minecraft client, JsonObject args) {
        Snapshot snapshot = lastSnapshot;
        if (snapshot == null || !snapshot.id().equals(args.get("observationId").getAsString())
                || snapshot.screen() != client.screen || !snapshot.view().equals(view(client))
                || snapshot.width() != client.getMainRenderTarget().width
                || snapshot.height() != client.getMainRenderTarget().height) {
            throw new IllegalStateException("Observation expired. Observe the current screen again.");
        }
        return snapshot;
    }

    private static double[] coordinates(Snapshot snapshot, JsonObject args) {
        if (args.has("nodeId")) {
            Node node = find(snapshot.view().nodes(), args.get("nodeId").getAsString());
            if (node == null || !node.enabled() || !node.visible() || node.width() <= 0 || node.height() <= 0) {
                throw new IllegalArgumentException("The node is unavailable in this observation");
            }
            return new double[]{node.x() + node.width() / 2.0, node.y() + node.height() / 2.0};
        }
        double x = args.get("x").getAsDouble();
        double y = args.get("y").getAsDouble();
        String space = args.has("space") ? args.get("space").getAsString() : "pixel";
        boolean gui = switch (space) {
            case "gui" -> true;
            case "pixel" -> false;
            default -> throw new IllegalArgumentException("Coordinate space must be gui or pixel");
        };
        int width = gui ? snapshot.view().guiWidth() : snapshot.width();
        int height = gui ? snapshot.view().guiHeight() : snapshot.height();
        if (!(x >= 0 && x < width && y >= 0 && y < height)) {
            throw new IllegalArgumentException("Coordinates are outside the observed frame");
        }
        return new double[]{x * snapshot.view().guiWidth() / width,
                y * snapshot.view().guiHeight() / height};
    }

    private Map<String, ?> hover(Minecraft client, JsonObject args) throws ReflectiveOperationException {
        Snapshot snapshot = currentObservation(client, args);
        if (client.screen == null || client.getOverlay() != null) {
            throw new IllegalStateException("There is no interactive screen");
        }
        double[] gui = coordinates(snapshot, args);
        setPointer(client, gui[0], gui[1]);
        client.screen.mouseMoved(gui[0], gui[1]);
        client.screen.afterMouseMove();
        return Map.of("guiX", gui[0], "guiY", gui[1]);
    }

    private static void setPointer(Minecraft client, double x, double y) throws ReflectiveOperationException {
        // Screen rendering uses GLFW logical-window coordinates, distinct from the framebuffer.
        // The mouse handler fields position the in-game cursor without sending desktop input.
        var horizontal = MouseHandler.class.getDeclaredField("xpos");
        var vertical = MouseHandler.class.getDeclaredField("ypos");
        horizontal.setAccessible(true);
        vertical.setAccessible(true);
        var window = client.getWindow();
        horizontal.setDouble(client.mouseHandler, x * window.getScreenWidth() / window.getGuiScaledWidth());
        vertical.setDouble(client.mouseHandler, y * window.getScreenHeight() / window.getGuiScaledHeight());
    }

    private void click(Minecraft client, Request request) {
        JsonObject args = request.arguments();
        Snapshot snapshot = currentObservation(client, args);
        Screen screen = client.screen;
        if (screen == null || client.getOverlay() != null) {
            throw new IllegalStateException("There is no interactive screen");
        }
        double[] gui = coordinates(snapshot, args);
        double x = gui[0];
        double y = gui[1];
        String buttonName = args.has("button") ? args.get("button").getAsString() : "left";
        int button = switch (buttonName) {
            case "left" -> 0;
            case "right" -> 1;
            default -> throw new IllegalArgumentException("Unsupported mouse button");
        };
        lastSnapshot = null;
        String actionId = snapshot.id();
        Map<String, ?> accepted = Map.of("actionId", actionId, "accepted", true, "guiX", x, "guiY", y);
        // A handler may synchronously load datapacks. Acknowledge admission before running it,
        // and expose its actual result separately so callers never retry a slow click.
        lastClick = Map.of("actionId", actionId, "state", "dispatching");
        if (!request.result().complete(accepted)) {
            lastClick = Map.of("actionId", actionId, "state", "cancelled");
            return;
        }
        try {
            screen.mouseMoved(x, y);
            screen.afterMouseAction();
            boolean handled = ClientHooks.onScreenMouseClickedPre(screen, x, y, button);
            if (!handled) {
                handled = screen.mouseClicked(x, y, button);
                handled = ClientHooks.onScreenMouseClickedPost(screen, x, y, button, handled);
            }
            // A click can replace the Screen. Its release must never reach that new screen.
            if (client.screen == screen && client.getOverlay() == null
                    && !ClientHooks.onScreenMouseReleasedPre(screen, x, y, button)) {
                boolean released = screen.mouseReleased(x, y, button);
                ClientHooks.onScreenMouseReleasedPost(screen, x, y, button, released);
            }
            lastClick = Map.of("actionId", actionId, "state", "finished", "handled", handled,
                    "screenChanged", screen != client.screen, "screen", screenName(client.screen));
        } catch (RuntimeException exception) {
            lastClick = Map.of("actionId", actionId, "state", "failed", "error", exception.toString());
            throw exception;
        }
    }

    private static View view(Minecraft client) {
        Screen screen = client.screen;
        return new View(screenName(screen), screen == null ? "" : screen.getTitle().getString(),
                client.getWindow().getGuiScaledWidth(), client.getWindow().getGuiScaledHeight(),
                client.getOverlay() != null, screen == null ? List.of() : nodes(screen, "", 0, new int[]{0}));
    }

    private static List<Node> nodes(ContainerEventHandler container, String prefix, int depth, int[] total) {
        List<Node> result = new ArrayList<>();
        if (depth >= 8) {
            return result;
        }
        int index = 0;
        for (GuiEventListener child : ModUi.children(container)) {
            if (++total[0] > 2048) {
                break;
            }
            String id = prefix + index++;
            if (child instanceof AbstractWidget widget) {
                result.add(new Node(id, child.getClass().getSimpleName(), widget.getMessage().getString(),
                        widget.getX(), widget.getY(), widget.getWidth(), widget.getHeight(), widget.visible,
                        widget.active, widget.isFocused(), ModUi.controlState(container, child), child instanceof ContainerEventHandler nested
                                ? nodes(nested, id + ".", depth + 1, total) : List.of()));
            } else if (child instanceof ContainerEventHandler nested) {
                result.add(new Node(id, child.getClass().getSimpleName(), "", 0, 0, 0, 0, true, false,
                        child.isFocused(), Map.of(), nodes(nested, id + ".", depth + 1, total)));
            }
        }
        return result;
    }

    private static Node find(List<Node> nodes, String id) {
        for (Node node : nodes) {
            if (node.id().equals(id)) {
                return node;
            }
            Node nested = find(node.children(), id);
            if (nested != null) {
                return nested;
            }
        }
        return null;
    }

    private static String screenName(Screen screen) {
        return screen == null ? "" : screen.getClass().getName();
    }

    private static Map<String, ?> inventory(Minecraft client) {
        if (client.player == null) {
            throw new IllegalStateException("The client is not in a world");
        }
        Map<String, Integer> counts = new LinkedHashMap<>();
        var inventory = client.player.getInventory();
        for (int index = 0; index < inventory.getContainerSize(); index++) {
            var stack = inventory.getItem(index);
            if (!stack.isEmpty()) {
                counts.merge(BuiltInRegistries.ITEM.getKey(stack.getItem()).toString(), stack.getCount(), Integer::sum);
            }
        }
        return Map.of("items", counts);
    }

    private static Map<String, ?> giveTestItem(Minecraft client, JsonObject arguments) throws ReflectiveOperationException {
        if (client.getSingleplayerServer() == null || client.player == null || !client.player.hasPermissions(2)) {
            throw new IllegalStateException("Giving items requires a local singleplayer test world with commands enabled");
        }
        ResourceLocation item = ResourceLocation.tryParse(arguments.get("item").getAsString());
        if (item == null || !BuiltInRegistries.ITEM.containsKey(item) || item.toString().equals("minecraft:air")) {
            throw new IllegalArgumentException("Unknown or empty item");
        }
        int count = arguments.has("count") ? arguments.get("count").getAsInt() : 1;
        if (count < 1 || count > 64) {
            throw new IllegalArgumentException("Test item count must be 1–64");
        }
        if (arguments.has("variant")) {
            String variant = arguments.get("variant").getAsString();
            if (!variant.equals("fully_charged") || !item.toString().equals("mekanism:creative_energy_cube")) {
                throw new IllegalArgumentException("Unsupported test item variant");
            }
            var stack = creativePowerFixture(BuiltInRegistries.ITEM.get(item).getDefaultInstance());
            var input = new ItemInput(stack.getItemHolder(), stack.getComponentsPatch());
            client.player.connection.sendCommand("give @s " + input.serialize(client.level.registryAccess()) + " " + count);
            return Map.of("requested", item.toString(), "count", count, "variant", variant);
        }
        client.player.connection.sendCommand("give @s " + item + " " + count);
        return Map.of("requested", item.toString(), "count", count);
    }

    private static ItemStack creativePowerFixture(ItemStack base) throws ReflectiveOperationException {
        var item = base.getItem();
        var variants = new ArrayList<ItemStack>();
        Consumer<ItemStack> collect = variants::add;
        item.getClass().getMethod("addItems", Holder.class, Consumer.class).invoke(item, base.getItemHolder(), collect);
        Class<?> storage = Class.forName("mekanism.common.util.StorageUtils", false, item.getClass().getClassLoader());
        var storedEnergy = storage.getMethod("getStoredEnergyFromAttachment", ItemStack.class);
        for (var variant : variants) {
            if ((long) storedEnergy.invoke(null, variant) > 0) {
                return variant;
            }
        }
        throw new IllegalStateException("Mekanism's charged creative cube variant is unavailable");
    }

    private record ClientState(boolean ready, String screen, boolean loading, boolean inWorld) {}
    private record Request(String method, JsonObject arguments, CompletableFuture<Map<String, ?>> result) {}
    private record Snapshot(String id, Screen screen, View view, int width, int height) {}
    private record View(String screen, String title, int guiWidth, int guiHeight, boolean loading, List<Node> nodes) {}
    private record Node(String id, String type, String text, int x, int y, int width, int height, boolean visible,
                        boolean enabled, boolean focused, Map<String, ?> state, List<Node> children) {}
}
