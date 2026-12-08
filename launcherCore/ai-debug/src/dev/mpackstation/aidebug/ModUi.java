package dev.mpackstation.aidebug;

import com.google.common.collect.Multimap;
import net.minecraft.client.gui.components.AbstractWidget;
import net.minecraft.client.gui.components.events.ContainerEventHandler;
import net.minecraft.client.gui.components.events.GuiEventListener;
import net.minecraft.client.gui.screens.Screen;
import net.minecraft.core.BlockPos;
import net.minecraft.core.Direction;
import net.minecraft.world.inventory.Slot;

import java.lang.reflect.Field;
import java.util.ArrayList;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.Optional;

final class ModUi {
    private static final String MEK_SCREEN = "mekanism.client.gui.GuiMekanism";
    private static final String MEK_SIDE_WINDOW = "mekanism.client.gui.element.window.GuiSideConfiguration";
    private static final String MEK_SIDE_BUTTON = "mekanism.client.gui.element.button.SideDataButton";
    private static final String ENDER_SCREEN = "com.enderio.core.client.gui.screen.EnderContainerScreen";
    private static final String ENDER_IO = "com.enderio.enderio.client.foundation.widgets.ioconfig.IOConfigOverlay";

    private ModUi() {}

    static List<? extends GuiEventListener> children(ContainerEventHandler container) {
        if (!(container instanceof Screen screen)) {
            return container.children();
        }
        List<GuiEventListener> all = new ArrayList<>(screen.children());
        for (var overlay : overlays(screen)) {
            if (!all.contains(overlay)) {
                all.add(overlay);
            }
        }
        return all;
    }

    static List<Map<String, ?>> visibleOverlays(Screen screen) throws ReflectiveOperationException {
        var result = new ArrayList<Map<String, ?>>();
        for (var overlay : overlays(screen)) {
            if (overlay instanceof AbstractWidget widget && widget.visible) {
                Map<String, ?> face = Map.of();
                if (overlay.getClass().getName().equals(ENDER_IO)) {
                    var selection = (Optional<?>) field(overlay.getClass(), "selection").get(overlay);
                    if (selection.isPresent()) {
                        Object entry = selection.orElseThrow();
                        var position = (BlockPos) field(entry.getClass(), "blockPos").get(entry);
                        var direction = (Direction) field(entry.getClass(), "side").get(entry);
                        face = Map.of("side", direction.getName(),
                                "position", List.of(position.getX(), position.getY(), position.getZ()));
                    }
                }
                result.add(Map.of("class", overlay.getClass().getName(), "x", widget.getX(), "y", widget.getY(),
                        "width", widget.getWidth(), "height", widget.getHeight(), "selectedFace", face));
            }
        }
        return result;
    }

    static Map<String, ?> controlState(ContainerEventHandler parent, GuiEventListener child) {
        Class<?> window = parent.getClass();
        if (!window.getName().equals(MEK_SIDE_WINDOW)) {
            return Map.of();
        }
        try {
            if (child.getClass().getName().equals(MEK_SIDE_BUTTON)) {
                Class<?> button = child.getClass();
                Object relative = field(button, "slotPos").get(child);
                Object tile = field(window, "tile").get(parent);
                var facing = (Direction) tile.getClass().getMethod("getDirection").invoke(tile);
                var side = (Direction) relative.getClass().getMethod("getDirection", Direction.class).invoke(relative, facing);
                var mode = button.getMethod("getDataType").invoke(child);
                return Map.of("role", "side_configuration", "relativeSide", enumName(relative),
                        "worldSide", side.getName(), "mode", enumName(mode),
                        "transmission", enumName(field(window, "currentType").get(parent)));
            }
            if (field(window, "ejectButton").get(parent) == child) {
                var currentConfig = window.getDeclaredMethod("getCurrentConfig");
                currentConfig.setAccessible(true);
                var config = currentConfig.invoke(parent);
                if (config != null) {
                    return Map.of("role", "auto_eject", "on", config.getClass().getMethod("isEjecting").invoke(config),
                            "transmission", enumName(field(window, "currentType").get(parent)));
                }
            }
        } catch (ReflectiveOperationException ignored) {
            // Keep the normal widget available when a different mod version changes these fields.
        }
        return Map.of();
    }

    static Map<String, ?> slotState(Slot slot) {
        Class<?> type = slot.getClass();
        if (!type.getName().startsWith("mekanism.common.inventory.container.slot.")) {
            return Map.of();
        }
        try {
            Object backing = type.getMethod("getInventorySlot").invoke(slot);
            if (backing != null) {
                return Map.of("inventoryType", backing.getClass().getSimpleName(),
                        "slotType", enumName(type.getMethod("getSlotType").invoke(slot)));
            }
        } catch (ReflectiveOperationException ignored) {
            // Some virtual slots have no separately exposed inventory slot.
        }
        return Map.of();
    }

    private static String enumName(Object value) {
        return value instanceof Enum<?> entry ? entry.name().toLowerCase(Locale.ROOT) : "";
    }

    private static List<GuiEventListener> overlays(Screen screen) {
        var result = new ArrayList<GuiEventListener>();
        for (Class<?> type = screen.getClass(); type != null; type = type.getSuperclass()) {
            try {
                Iterable<?> elements;
                if (type.getName().equals(MEK_SCREEN)) {
                    elements = (Iterable<?>) type.getMethod("getWindows").invoke(screen);
                } else if (type.getName().equals(ENDER_SCREEN)) {
                    elements = ((Multimap<?, ?>) field(type, "overlayWidgets").get(screen)).values();
                } else {
                    continue;
                }
                for (Object element : elements) {
                    if (element instanceof GuiEventListener listener) {
                        result.add(listener);
                    }
                }
            } catch (ReflectiveOperationException exception) {
                // Standard widgets remain available if a mod changes its private overlay structure.
                return List.of();
            }
        }
        return result;
    }

    private static Field field(Class<?> type, String name) throws ReflectiveOperationException {
        Field field = type.getDeclaredField(name);
        field.setAccessible(true);
        return field;
    }
}
