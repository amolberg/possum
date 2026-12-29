import QtQuick
import QtQuick.Controls as QQC2
import QtQuick.Layouts
import org.kde.kirigami as Kirigami
import org.kde.kirigamiaddons.formcard as FormCard

Kirigami.ApplicationWindow {
    id: root

    required property var possum

    readonly property var overview: possum.overview
    readonly property var openrgb: overview.openrgb ?? ({})
    readonly property bool loaded: overview.hardware !== undefined
    readonly property var hardware: loaded ? overview.hardware : []
    readonly property var devices: hardware.filter(item => item.id && item.kind !== "Monitor")
    readonly property var monitors: hardware.filter(item => item.kind === "Monitor")
    readonly property var unsupported: hardware.filter(item => item.status === "unsupported")

    title: "Possum"
    width: Kirigami.Units.gridUnit * 34
    height: Kirigami.Units.gridUnit * 44
    minimumWidth: Kirigami.Units.gridUnit * 20
    minimumHeight: Kirigami.Units.gridUnit * 20

    // Hardware may have been plugged in, or settings changed in a terminal.
    onActiveChanged: if (active && loaded) possum.refresh()

    function statusColor(status) {
        switch (status) {
        case "ready": return Kirigami.Theme.positiveTextColor;
        case "left": return Kirigami.Theme.neutralTextColor;
        case "blocked": return Kirigami.Theme.negativeTextColor;
        }
        return Kirigami.Theme.disabledTextColor;
    }

    function capitalized(text) {
        return text.charAt(0).toUpperCase() + text.slice(1);
    }

    component StatusDot: Rectangle {
        property string status

        implicitWidth: Kirigami.Units.smallSpacing * 2
        implicitHeight: implicitWidth
        radius: width / 2
        color: root.statusColor(status)
    }

    component HardwareIcon: RowLayout {
        property var item

        readonly property var names: ({
            "Motherboard": "cpu",
            "Graphics card": "video-card-inactive",
            "Keyboard": "input-keyboard",
            "Mouse": "input-mouse",
            "Audio": "audio-headphones",
            "Camera": "camera-web",
            "Monitor": "monitor"
        })

        spacing: Kirigami.Units.largeSpacing

        StatusDot { status: parent.item.status }
        Kirigami.Icon {
            source: parent.names[parent.item.kind] ?? "preferences-desktop-peripherals"
            implicitWidth: Kirigami.Units.iconSizes.smallMedium
            implicitHeight: Kirigami.Units.iconSizes.smallMedium
        }
    }

    component LegendEntry: RowLayout {
        property string status
        property alias text: label.text

        spacing: Kirigami.Units.smallSpacing

        StatusDot { status: parent.status }
        QQC2.Label {
            id: label
            font: Kirigami.Theme.smallFont
            color: Kirigami.Theme.disabledTextColor
        }
    }

    pageStack.initialPage: FormCard.FormCardPage {
        title: "Possum"

        header: Kirigami.InlineMessage {
            position: Kirigami.InlineMessage.Position.Header
            type: Kirigami.MessageType.Error
            text: root.possum.error
            visible: text.length > 0
        }

        QQC2.BusyIndicator {
            Layout.alignment: Qt.AlignHCenter
            Layout.topMargin: Kirigami.Units.gridUnit * 4
            visible: !root.loaded && root.possum.error.length === 0
        }

        FormCard.FormCard {
            Layout.topMargin: Kirigami.Units.largeSpacing * 2
            visible: root.loaded

            FormCard.FormTextDelegate {
                leading: Kirigami.Icon {
                    source: "possum"
                    implicitWidth: Kirigami.Units.iconSizes.large
                    implicitHeight: Kirigami.Units.iconSizes.large
                }
                text: root.overview.asleep ? "Your PC is playing dead" : "Your PC is awake"
                description: root.overview.lock
                    ? "To wake it up again, keep moving the mouse or tapping keys until the lock screen appears, then unlock it."
                    : "To wake it up again, run “possum wake”, for example over SSH."
                textItem.font.weight: Font.DemiBold
                descriptionItem.wrapMode: Text.WordWrap
            }
            FormCard.FormButtonDelegate {
                visible: !root.overview.asleep
                icon.name: "system-suspend-symbolic"
                text: "Play dead…"
                onClicked: root.possum.sleep()
            }
            FormCard.FormButtonDelegate {
                visible: !root.overview.asleep
                icon.name: "chronometer-symbolic"
                text: "Try it for 30 seconds"
                onClicked: root.possum.tryOut()
            }
            FormCard.FormButtonDelegate {
                visible: root.overview.asleep === true
                icon.name: "system-reboot-symbolic"
                text: "Wake up"
                onClicked: root.possum.wake()
            }
        }

        Flow {
            Layout.alignment: Qt.AlignHCenter
            Layout.margins: Kirigami.Units.largeSpacing
            spacing: Kirigami.Units.largeSpacing * 2
            visible: root.loaded

            LegendEntry { status: "ready"; text: "Goes dark" }
            LegendEntry { status: "left"; text: "Left on by you" }
            LegendEntry { status: "blocked"; text: "Can’t be turned off now" }
            LegendEntry { status: "unsupported"; text: "Not supported" }
        }

        FormCard.FormHeader {
            title: "Lights to turn off"
            visible: root.devices.length > 0
        }
        FormCard.FormCard {
            visible: root.devices.length > 0

            Repeater {
                model: root.devices

                FormCard.FormSwitchDelegate {
                    required property var modelData

                    leading: HardwareIcon { item: modelData }
                    text: modelData.name
                    description: modelData.kind === "Other" ? root.capitalized(modelData.detail) : modelData.kind + ": " + modelData.detail
                    checked: modelData.choice !== "leave"
                    onToggled: root.possum.set(modelData.id, checked ? "dark" : "leave")
                }
            }
        }

        FormCard.FormHeader {
            title: "Monitors"
            visible: root.monitors.length > 0
        }
        FormCard.FormCard {
            visible: root.monitors.length > 0

            FormCard.FormSwitchDelegate {
                text: "Turn monitors off"
                description: "Switch this off to only turn off lights"
                checked: root.overview.monitors === true
                onToggled: root.possum.set("monitors", checked ? "dark" : "leave")
            }
            Repeater {
                model: root.overview.monitors ? root.monitors : []

                FormCard.FormComboBoxDelegate {
                    required property var modelData

                    readonly property var labels: ({
                        "dark": modelData.choices.includes("standby") ? "Power off" : "Standby",
                        "standby": "Standby",
                        "leave": "Leave on"
                    })

                    text: modelData.name
                    status: Kirigami.MessageType.Warning
                    statusMessage: modelData.status === "blocked" ? root.capitalized(modelData.detail) : ""
                    model: modelData.choices.map(choice => labels[choice])
                    currentIndex: modelData.choices.indexOf(modelData.choice)
                    onActivated: index => root.possum.set(modelData.id, modelData.choices[index])
                }
            }
        }

        FormCard.FormHeader {
            title: "Settings"
            visible: root.loaded
        }
        FormCard.FormCard {
            visible: root.loaded

            FormCard.FormSwitchDelegate {
                text: "Lock the session while playing dead"
                description: "Without this, only “possum wake” wakes the PC, and anyone can type on it"
                checked: root.overview.lock === true
                onToggled: root.possum.set("lock", checked ? "on" : "off")
            }
            FormCard.FormSwitchDelegate {
                text: "Motherboard and graphics card lighting"
                description: "Keep it on while you use the PC. Takes effect immediately."
                checked: root.overview.lights === true
                onToggled: root.possum.setLights(checked)
            }
        }

        FormCard.FormHeader {
            title: "OpenRGB"
            visible: root.loaded
        }
        FormCard.FormCard {
            visible: root.loaded

            FormCard.FormSwitchDelegate {
                text: "Use OpenRGB for more devices"
                description: root.openrgb.installed
                    ? "Controls keyboards, mice, memory, fans and more that possum has no driver for"
                    : "OpenRGB is not installed. With it, possum can control many more devices."
                enabled: root.openrgb.installed === true
                checked: root.openrgb.installed === true && root.openrgb.enabled === true
                onToggled: root.possum.set("openrgb", checked ? "on" : "off")
            }
            FormCard.FormComboBoxDelegate {
                readonly property var profiles: root.openrgb.profiles ?? []

                visible: root.openrgb.installed === true && root.openrgb.enabled === true
                text: "Lights after waking up"
                description: "OpenRGB often can’t tell how a device was lit. Save a profile in OpenRGB and choose it here to get your lights back for certain."
                model: ["As before, if known"].concat(profiles)
                currentIndex: profiles.indexOf(root.openrgb.profile) + 1
                onActivated: index => root.possum.set("openrgb-profile", index === 0 ? "none" : profiles[index - 1])
            }
            FormCard.FormTextDelegate {
                visible: (root.openrgb.error ?? "") !== ""
                leading: StatusDot { status: "blocked" }
                text: "OpenRGB does not work"
                description: root.openrgb.error ?? ""
                descriptionItem.wrapMode: Text.WordWrap
            }
        }

        FormCard.FormHeader {
            title: "Not supported"
            visible: root.unsupported.length > 0
        }
        FormCard.FormCard {
            visible: root.unsupported.length > 0

            Repeater {
                model: root.unsupported

                FormCard.FormTextDelegate {
                    required property var modelData

                    leading: HardwareIcon { item: modelData }
                    text: modelData.name
                    description: modelData.kind
                }
            }
            FormCard.FormSectionText {
                text: root.openrgb.installed ? "If these have lights, they stay on." : "If these have lights, they stay on. Installing OpenRGB may help."
            }
        }

        FormCard.FormHeader {
            title: "Good to know"
            visible: root.loaded
        }
        FormCard.FormCard {
            visible: root.loaded

            Repeater {
                model: root.overview.limitations ?? []

                FormCard.FormSectionText {
                    required property string modelData

                    text: modelData
                }
            }
        }
    }
}
